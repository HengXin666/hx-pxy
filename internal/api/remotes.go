package api

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/HengXin666/hx-pxy/internal/remote"
)

// Remote servers (docs/CLIENT_UNIFY.md §6.3): this daemon registers remote
// hx-pxyd servers and forwards management requests to them, so the Qt client
// and the Web console manage a remote by changing a path prefix.

// RemotesPath is the registry collection; RemotesPrefix + {id}[/test|/api/...].
const (
	RemotesPath   = "/api/v1/remotes"
	RemotesPrefix = "/api/v1/remotes/"
)

// RemoteService is the remote registry and connection resolver.
type RemoteService interface {
	List(context.Context) ([]remote.Remote, error)
	Get(context.Context, string) (remote.Remote, error)
	Create(context.Context, remote.Input) (remote.Remote, error)
	Update(context.Context, string, remote.Input) (remote.Remote, error)
	Delete(context.Context, string) error
	Test(context.Context, string) (remote.TestResult, error)
	Dial(context.Context, string) (remote.Endpoint, func(), error)
	Transport() http.RoundTripper
}

/*
远程服务器: 本机守护进程登记远程 hx-pxyd 并透传管理 API
.agents/notes/implemented/feature/2026-12-20-remote-servers.md
*/
func WithRemotes(service RemoteService) Option {
	return func(server *Server) error {
		if service == nil {
			return errors.New("remote service is required")
		}
		server.remotes = service
		return nil
	}
}

func (s *Server) registerRemoteRoutes(mux *http.ServeMux) {
	if s.remotes == nil {
		return
	}
	mux.HandleFunc(RemotesPath, s.handleRemotes)
	mux.HandleFunc(RemotesPrefix, s.handleRemote)
}

func (s *Server) handleRemotes(writer http.ResponseWriter, request *http.Request) {
	switch request.Method {
	case http.MethodGet:
		items, err := s.remotes.List(request.Context())
		if err != nil {
			s.handleError(writer, request, err)
			return
		}
		writeJSON(writer, http.StatusOK, map[string]any{"items": items})
	case http.MethodPost:
		var input remote.Input
		if err := decodeJSONBody(writer, request, &input); err != nil {
			s.writeAPIError(writer, request, http.StatusBadRequest, "invalid_request", err.Error())
			return
		}
		created, err := s.remotes.Create(request.Context(), input)
		if err != nil {
			s.handleRemoteError(writer, request, err)
			return
		}
		writeJSON(writer, http.StatusCreated, created)
	default:
		methodNotAllowed(writer, request, http.MethodGet, http.MethodPost)
	}
}

// handleRemote serves /remotes/{id}, /remotes/{id}/test and the passthrough
// /remotes/{id}/api/{path...}.
func (s *Server) handleRemote(writer http.ResponseWriter, request *http.Request) {
	rest := strings.TrimPrefix(request.URL.Path, RemotesPrefix)
	id, tail, _ := strings.Cut(rest, "/")
	if id == "" {
		http.NotFound(writer, request)
		return
	}
	switch {
	case tail == "":
		s.handleRemoteItem(writer, request, id)
	case tail == "test":
		if request.Method != http.MethodPost {
			methodNotAllowed(writer, request, http.MethodPost)
			return
		}
		result, err := s.remotes.Test(request.Context(), id)
		if err != nil {
			s.handleRemoteError(writer, request, err)
			return
		}
		writeJSON(writer, http.StatusOK, result)
	case tail == "terminal/session":
		s.handleRemoteTerminalSession(writer, request, id)
	case tail == "api" || strings.HasPrefix(tail, "api/"):
		s.handleRemotePassthrough(writer, request, id)
	default:
		http.NotFound(writer, request)
	}
}

func (s *Server) handleRemoteItem(writer http.ResponseWriter, request *http.Request, id string) {
	switch request.Method {
	case http.MethodGet:
		item, err := s.remotes.Get(request.Context(), id)
		if err != nil {
			s.handleRemoteError(writer, request, err)
			return
		}
		writeJSON(writer, http.StatusOK, item)
	case http.MethodPut:
		var input remote.Input
		if err := decodeJSONBody(writer, request, &input); err != nil {
			s.writeAPIError(writer, request, http.StatusBadRequest, "invalid_request", err.Error())
			return
		}
		updated, err := s.remotes.Update(request.Context(), id, input)
		if err != nil {
			s.handleRemoteError(writer, request, err)
			return
		}
		s.remoteSessions.drop(id)
		writeJSON(writer, http.StatusOK, updated)
	case http.MethodDelete:
		if err := s.remotes.Delete(request.Context(), id); err != nil {
			s.handleRemoteError(writer, request, err)
			return
		}
		s.remoteSessions.drop(id)
		writer.WriteHeader(http.StatusNoContent)
	default:
		methodNotAllowed(writer, request, http.MethodGet, http.MethodPut, http.MethodDelete)
	}
}

// handleRemoteError maps registry and connection errors. A connection failure
// is a 502 whose code says why; its message never carries the API key.
// Connection codes carry a remote_ prefix in error bodies (remote_unreachable,
// remote_unauthorized, remote_tls_error), so a client never reads a refused
// remote key as its own credential failing.
func (s *Server) handleRemoteError(writer http.ResponseWriter, request *http.Request, err error) {
	var failure *remote.Failure
	switch {
	case errors.Is(err, remote.ErrNotFound):
		s.writeAPIError(writer, request, http.StatusNotFound, "not_found", "remote not found")
	case errors.Is(err, remote.ErrInvalid):
		s.writeAPIError(writer, request, http.StatusUnprocessableEntity, "validation_failed", err.Error())
	case errors.Is(err, remote.ErrConflict):
		s.writeAPIError(writer, request, http.StatusConflict, "conflict", "a remote with this name already exists")
	case errors.As(err, &failure):
		s.writeAPIError(writer, request, http.StatusBadGateway, remoteErrorCode(failure), failure.Message)
	default:
		s.handleError(writer, request, err)
	}
}

func remoteErrorCode(failure *remote.Failure) string { return "remote_" + failure.Code }

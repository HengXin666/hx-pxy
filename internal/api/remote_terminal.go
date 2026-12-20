package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/HengXin666/hx-pxy/internal/remote"
)

// Remote terminal (docs/CLIENT_API.md §7.4). The remote's terminal routes take
// a cookie session that passed the remote's two-factor check, never an API
// key. POST /api/v1/remotes/{id}/terminal/session sends the user's TOTP code
// to the remote with the API key; the remote checks it and opens a session,
// which this daemon keeps in memory and presents on the remote's terminal
// routes. The session never reaches the client, like the API key.

const remoteSessionReplyLimit = 64 << 10

// remoteTerminalSession is the remote's session cookie value and its CSRF token.
type remoteTerminalSession struct {
	token string
	csrf  string
}

// remoteTerminalSessions maps a remote id to its held session. It is memory
// only: a daemon restart asks for a new code.
type remoteTerminalSessions struct {
	mu       sync.Mutex
	byRemote map[string]remoteTerminalSession
}

func (r *remoteTerminalSessions) get(id string) (remoteTerminalSession, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	session, ok := r.byRemote[id]
	return session, ok
}

func (r *remoteTerminalSessions) set(id string, session remoteTerminalSession) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.byRemote == nil {
		r.byRemote = make(map[string]remoteTerminalSession)
	}
	r.byRemote[id] = session
}

func (r *remoteTerminalSessions) drop(id string) (remoteTerminalSession, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	session, ok := r.byRemote[id]
	delete(r.byRemote, id)
	return session, ok
}

// remoteTerminalRoute reports a remote path under /api/v1/terminal, which
// takes the held session instead of the API key.
func remoteTerminalRoute(remotePath string) bool {
	return remotePath == "terminal" || strings.HasPrefix(remotePath, "terminal/")
}

func (s *Server) writeRemoteTwoFactorRequired(writer http.ResponseWriter, request *http.Request) {
	s.writeAPIError(writer, request, http.StatusForbidden, "remote_terminal_requires_two_factor_verification",
		"enter a current two-factor code of the remote: POST /api/v1/remotes/{id}/terminal/session")
}

/*
远程终端: 本机守护进程持有远程的 2FA 会话, 终端路由带它而不是 API Key
.agents/notes/implemented/feature/2026-12-20-remote-terminal.md
*/
func (s *Server) handleRemoteTerminalSession(writer http.ResponseWriter, request *http.Request, id string) {
	switch request.Method {
	case http.MethodPost:
		var body struct {
			Code string `json:"code"`
		}
		if err := decodeJSONBody(writer, request, &body); err != nil {
			s.writeAPIError(writer, request, http.StatusBadRequest, "invalid_request", err.Error())
			return
		}
		s.openRemoteTerminalSession(writer, request, id, body.Code)
	case http.MethodDelete:
		if _, err := s.remotes.Get(request.Context(), id); err != nil {
			s.handleRemoteError(writer, request, err)
			return
		}
		if held, ok := s.remoteSessions.drop(id); ok {
			s.logoutRemote(request.Context(), id, held)
		}
		writer.WriteHeader(http.StatusNoContent)
	default:
		methodNotAllowed(writer, request, http.MethodPost, http.MethodDelete)
	}
}

func (s *Server) openRemoteTerminalSession(writer http.ResponseWriter, request *http.Request, id, code string) {
	ctx, cancel := context.WithTimeout(request.Context(), remoteTimeout)
	defer cancel()
	endpoint, release, err := s.remotes.Dial(ctx, id)
	if err != nil {
		s.handleRemoteError(writer, request, err)
		return
	}
	defer release()
	payload, _ := json.Marshal(map[string]string{"code": code})
	out, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.Base.JoinPath("api", "v1", "auth", "2fa", "session").String(), bytes.NewReader(payload))
	if err != nil {
		s.handleError(writer, request, err)
		return
	}
	out.Header.Set("Content-Type", "application/json")
	out.Header.Set("Authorization", "Bearer "+endpoint.APIKey)
	response, err := s.remotes.Transport().RoundTrip(out)
	if err != nil {
		failure := remote.Classify(err)
		s.writeAPIError(writer, request, http.StatusBadGateway, remoteErrorCode(failure), failure.Message)
		return
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, remoteSessionReplyLimit))
	if err != nil {
		failure := remote.Classify(err)
		s.writeAPIError(writer, request, http.StatusBadGateway, remoteErrorCode(failure), failure.Message)
		return
	}
	switch {
	case response.StatusCode == http.StatusCreated:
		var opened twoFactorSessionResponse
		if json.Unmarshal(raw, &opened) != nil || opened.Token == "" {
			s.writeAPIError(writer, request, http.StatusBadGateway, "remote_bad_reply", "the remote answered without a session")
			return
		}
		if previous, ok := s.remoteSessions.drop(id); ok {
			s.logoutRemote(request.Context(), id, previous)
		}
		s.remoteSessions.set(id, remoteTerminalSession{token: opened.Token, csrf: opened.CSRFToken})
		s.logger.Info("remote terminal session opened", "remote_id", id)
		writeJSON(writer, http.StatusOK, map[string]any{"status": "verified", "expires_at": opened.ExpiresAt})
	case response.StatusCode == http.StatusUnauthorized:
		s.writeAPIError(writer, request, http.StatusBadGateway, "remote_unauthorized", "remote rejected the API key")
	case response.StatusCode == http.StatusNotFound || response.StatusCode == http.StatusMethodNotAllowed:
		s.writeAPIError(writer, request, http.StatusBadGateway, "remote_terminal_unsupported",
			"the remote hx-pxyd is too old for a remote terminal; update it first")
	default:
		// The remote's own answer: invalid_two_factor_code, two_factor_not_enabled, two_factor_locked_out.
		writer.Header().Set("Content-Type", "application/json; charset=utf-8")
		writer.WriteHeader(response.StatusCode)
		_, _ = writer.Write(raw)
	}
}

// logoutRemote ends a dropped session on the remote, best effort: an
// unreachable remote lets it lapse on its own.
func (s *Server) logoutRemote(parent context.Context, id string, held remoteTerminalSession) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), 5*time.Second)
	defer cancel()
	endpoint, release, err := s.remotes.Dial(ctx, id)
	if err != nil {
		return
	}
	defer release()
	out, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.Base.JoinPath("api", "v1", "auth", "logout").String(), nil)
	if err != nil {
		return
	}
	out.Header.Set("Cookie", sessionCookieName+"="+held.token)
	out.Header.Set("X-CSRF-Token", held.csrf)
	response, err := s.remotes.Transport().RoundTrip(out)
	if err != nil {
		return
	}
	_ = response.Body.Close()
}

// applyRemoteCredential sets the credential a passthrough request presents:
// the held session on terminal routes, the API key everywhere else.
func applyRemoteCredential(header http.Header, method string, endpoint remote.Endpoint, held *remoteTerminalSession) {
	for _, name := range strippedRemoteHeaders {
		header.Del(name)
	}
	if held != nil {
		header.Set("Cookie", sessionCookieName+"="+held.token)
		if !readMethod(method) {
			header.Set("X-CSRF-Token", held.csrf)
		}
		return
	}
	if endpoint.APIKey != "" {
		header.Set("Authorization", "Bearer "+endpoint.APIKey)
	}
}

// sameOrigin accepts a request without Origin (a desktop client) or one whose
// Origin host is this daemon's, so a page elsewhere cannot open the remote
// terminal with a browser's ambient credentials.
func sameOrigin(request *http.Request) bool {
	origin := request.Header.Get("Origin")
	if origin == "" {
		return true
	}
	parsed, err := url.Parse(origin)
	return err == nil && strings.EqualFold(parsed.Host, request.Host)
}

package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/HengXin666/hx-pxy/internal/listener"
)

// ListenerUsageService answers which listeners are still used and deletes
// idle ones (CLIENT_API §3.10.2).
type ListenerUsageService interface {
	Usage(context.Context) ([]listener.Usage, time.Time, error)
	DeleteUnused(context.Context, []string, int) ([]listener.Usage, error)
}

// WithListenerUsage serves GET /client/listeners/usage and
// POST /client/listeners/unused/delete.
/*
中转页「最近使用」与闲置监听器批量删除的接口
.agents/notes/implemented/feature/2027-01-01-listener-used-by.md
*/
func WithListenerUsage(service ListenerUsageService) Option {
	return func(server *Server) error {
		if service == nil {
			return errors.New("listener usage service is required")
		}
		server.listenerUsage = service
		return nil
	}
}

func (s *Server) listenerUsageRoutes(mux *http.ServeMux) {
	if s.listenerUsage == nil {
		return
	}
	p := strings.TrimSuffix(ClientPrefix, "/") + "/listeners"
	mux.HandleFunc("GET "+p+"/usage", s.handleClientListenerUsage)
	mux.HandleFunc("POST "+p+"/unused/delete", s.handleClientDeleteUnused)
}

type listenerUsageResponse struct {
	SharedMemberTrackedSince *time.Time       `json:"shared_member_tracked_since,omitempty"`
	Items                    []listener.Usage `json:"items"`
}

func (s *Server) handleClientListenerUsage(writer http.ResponseWriter, request *http.Request) {
	items, since, err := s.listenerUsage.Usage(request.Context())
	if err != nil {
		s.handleError(writer, request, err)
		return
	}
	since = since.UTC()
	s.writeClientJSON(writer, http.StatusOK, listenerUsageResponse{SharedMemberTrackedSince: &since, Items: nonNilUsage(items)})
}

// unusedDelete is the owner's ticked ids and the idle window the page
// filtered by; both are required so a client bug never deletes by default.
type unusedDelete struct {
	IDs      *[]string `json:"ids"`
	IdleDays *int      `json:"idle_days"`
}

func (s *Server) handleClientDeleteUnused(writer http.ResponseWriter, request *http.Request) {
	var body unusedDelete
	if !s.decodeClientBody(writer, request, &body) {
		return
	}
	if body.IDs == nil || body.IdleDays == nil {
		s.writeAPIError(writer, request, http.StatusBadRequest, "invalid_request", "ids and idle_days are required")
		return
	}
	deleted, err := s.listenerUsage.DeleteUnused(request.Context(), *body.IDs, *body.IdleDays)
	if err != nil {
		s.handleError(writer, request, err)
		return
	}
	s.writeClientJSON(writer, http.StatusOK, listenerUsageResponse{Items: nonNilUsage(deleted)})
}

func nonNilUsage(items []listener.Usage) []listener.Usage {
	if items == nil {
		return []listener.Usage{}
	}
	return items
}

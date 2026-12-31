package api

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/HengXin666/hx-pxy/internal/listener"
)

// ListenerRepinService previews and applies moving listeners off pinned nodes
// that went away (CLIENT_API §3.10.1).
type ListenerRepinService interface {
	RepinPlan(context.Context) ([]listener.Repin, error)
	Repin(context.Context, []string) ([]listener.Repin, error)
	DeleteWithheld(context.Context, []string) ([]listener.Repin, error)
}

// WithListenerRepin serves GET/POST /client/listeners/repin and
// POST /client/listeners/withheld/delete.
/*
改钉先预览再勾选应用, 没有替代的扣下监听器可批量删除
.agents/notes/implemented/feature/2026-12-31-repin-preview.md
*/
func WithListenerRepin(service ListenerRepinService) Option {
	return func(server *Server) error {
		if service == nil {
			return errors.New("listener repin service is required")
		}
		server.repin = service
		return nil
	}
}

func (s *Server) repinRoutes(mux *http.ServeMux) {
	if s.repin == nil {
		return
	}
	p := strings.TrimSuffix(ClientPrefix, "/") + "/listeners"
	mux.HandleFunc("GET "+p+"/repin", s.handleClientRepinPlan)
	mux.HandleFunc("POST "+p+"/repin", s.handleClientRepin)
	mux.HandleFunc("POST "+p+"/withheld/delete", s.handleClientDeleteWithheld)
}

type repinResponse struct {
	Items []listener.Repin `json:"items"`
}

func (s *Server) handleClientRepinPlan(writer http.ResponseWriter, request *http.Request) {
	plan, err := s.repin.RepinPlan(request.Context())
	if err != nil {
		s.handleError(writer, request, err)
		return
	}
	s.writeClientJSON(writer, http.StatusOK, repinResponse{Items: nonNilRepins(plan)})
}

// repinIDs is the body of both writes: the listener ids the owner ticked.
// An absent list is refused rather than read as "all", so a client bug can
// never move or delete every row.
type repinIDs struct {
	IDs *[]string `json:"ids"`
}

func (s *Server) decodeRepinIDs(writer http.ResponseWriter, request *http.Request) ([]string, bool) {
	var body repinIDs
	if !s.decodeClientBody(writer, request, &body) {
		return nil, false
	}
	if body.IDs == nil {
		s.writeAPIError(writer, request, http.StatusBadRequest, "invalid_request", "ids is required")
		return nil, false
	}
	return *body.IDs, true
}

func (s *Server) handleClientRepin(writer http.ResponseWriter, request *http.Request) {
	ids, ok := s.decodeRepinIDs(writer, request)
	if !ok {
		return
	}
	moved, err := s.repin.Repin(request.Context(), ids)
	if err != nil {
		s.handleError(writer, request, err)
		return
	}
	s.writeClientJSON(writer, http.StatusOK, repinResponse{Items: nonNilRepins(moved)})
}

func (s *Server) handleClientDeleteWithheld(writer http.ResponseWriter, request *http.Request) {
	ids, ok := s.decodeRepinIDs(writer, request)
	if !ok {
		return
	}
	deleted, err := s.repin.DeleteWithheld(request.Context(), ids)
	if err != nil {
		s.handleError(writer, request, err)
		return
	}
	s.writeClientJSON(writer, http.StatusOK, repinResponse{Items: nonNilRepins(deleted)})
}

func nonNilRepins(items []listener.Repin) []listener.Repin {
	if items == nil {
		return []listener.Repin{}
	}
	return items
}

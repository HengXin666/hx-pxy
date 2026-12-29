package api

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/HengXin666/hx-pxy/internal/checkup"
)

// The one-click checkup (CLIENT_API §3.10): the whole chain, daemon to
// remote tunnel, with a cause and a fix per failing link.

// CheckupService runs the checkup and its registered repairs.
type CheckupService interface {
	Run(context.Context) (checkup.Report, error)
	Repair(context.Context, string) (checkup.RepairResult, error)
}

// WithCheckup serves POST /client/checkup and /client/checkup/repair.
/*
一键诊断: 逐层查链路, 红灯给原因与修复建议
.agents/notes/implemented/feature/2026-12-29-checkup-chain.md
*/
func WithCheckup(service CheckupService) Option {
	return func(server *Server) error {
		if service == nil {
			return errors.New("checkup service is required")
		}
		server.checkup = service
		return nil
	}
}

func (s *Server) checkupRoutes(mux *http.ServeMux) {
	if s.checkup == nil {
		return
	}
	p := strings.TrimSuffix(ClientPrefix, "/") + "/checkup"
	mux.HandleFunc("POST "+p, s.handleClientCheckup)
	mux.HandleFunc("POST "+p+"/repair", s.handleClientCheckupRepair)
}

// handleClientCheckup changes no revisioned state, so it takes no If-Match
// and no body.
func (s *Server) handleClientCheckup(writer http.ResponseWriter, request *http.Request) {
	report, err := s.checkup.Run(request.Context())
	if err != nil {
		s.writeCheckupError(writer, request, err)
		return
	}
	s.writeClientJSON(writer, http.StatusOK, report)
}

func (s *Server) handleClientCheckupRepair(writer http.ResponseWriter, request *http.Request) {
	var body struct {
		Action string `json:"action"`
	}
	if !s.decodeClientBody(writer, request, &body) {
		return
	}
	result, err := s.checkup.Repair(request.Context(), strings.TrimSpace(body.Action))
	if err != nil {
		s.writeCheckupError(writer, request, err)
		return
	}
	s.writeClientJSON(writer, http.StatusOK, result)
}

func (s *Server) writeCheckupError(writer http.ResponseWriter, request *http.Request, err error) {
	switch {
	case errors.Is(err, checkup.ErrBusy):
		s.writeAPIError(writer, request, http.StatusConflict, "checkup_busy", "another checkup or repair is running")
	case errors.Is(err, checkup.ErrClientAction):
		s.writeAPIError(writer, request, http.StatusBadRequest, "client_action", "the client runs this action itself (environment repair preview)")
	case errors.Is(err, checkup.ErrUnknownAction):
		s.writeAPIError(writer, request, http.StatusNotFound, "unknown_action", "no repairer offers this action")
	default:
		s.writeClientError(writer, request, err)
	}
}

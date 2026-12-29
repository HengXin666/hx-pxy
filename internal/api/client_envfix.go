package api

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
	"github.com/HengXin666/hx-pxy/internal/envrepair"
)

// EnvRepairService is the environment repair (internal/envrepair).
type EnvRepairService interface {
	Plan(context.Context) (envrepair.Plan, error)
	Apply(context.Context, []string) (envrepair.ApplyResult, error)
	Backups() ([]envrepair.Backup, error)
	Undo(context.Context, string) (envrepair.Backup, error)
}

// WithEnvRepair registers /api/v1/client/envfix (CLIENT_API §3.9); it needs
// WithClient for the client token.
/*
一键修复环境: 预览后带备份清理代理残留, 可撤销
.agents/notes/implemented/feature/2026-12-29-env-repair.md
*/
func WithEnvRepair(service EnvRepairService) Option {
	return func(server *Server) error {
		if service == nil {
			return errors.New("env repair service is required")
		}
		server.envRepair = service
		return nil
	}
}

func (s *Server) envRepairRoutes(mux *http.ServeMux) {
	if s.envRepair == nil {
		return
	}
	p := strings.TrimSuffix(ClientPrefix, "/") + "/envfix"
	mux.HandleFunc("GET "+p, s.handleEnvRepairPlan)
	mux.HandleFunc("POST "+p+"/apply", s.handleEnvRepairApply)
	mux.HandleFunc("GET "+p+"/backups", s.handleEnvRepairBackups)
	mux.HandleFunc("POST "+p+"/backups/{id}/undo", s.handleEnvRepairUndo)
}

func (s *Server) handleEnvRepairPlan(writer http.ResponseWriter, request *http.Request) {
	plan, err := s.envRepair.Plan(request.Context())
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeClientJSON(writer, http.StatusOK, plan)
}

// handleEnvRepairApply runs the listed action ids, the ones the person
// confirmed in a preview.
func (s *Server) handleEnvRepairApply(writer http.ResponseWriter, request *http.Request) {
	var body struct {
		IDs []string `json:"ids"`
	}
	if !s.decodeClientBody(writer, request, &body) {
		return
	}
	if len(body.IDs) == 0 || len(body.IDs) > 256 {
		s.writeClientError(writer, request, invalidRequest(errors.New("ids must list 1 to 256 actions")))
		return
	}
	result, err := s.envRepair.Apply(request.Context(), body.IDs)
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeClientJSON(writer, http.StatusOK, result)
}

func (s *Server) handleEnvRepairBackups(writer http.ResponseWriter, request *http.Request) {
	backups, err := s.envRepair.Backups()
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeClientJSON(writer, http.StatusOK, struct {
		Backups []envrepair.Backup `json:"backups"`
	}{backups})
}

func (s *Server) handleEnvRepairUndo(writer http.ResponseWriter, request *http.Request) {
	backup, err := s.envRepair.Undo(request.Context(), request.PathValue("id"))
	switch {
	case errors.Is(err, envrepair.ErrNotFound):
		s.writeClientError(writer, request, clientprofile.ErrNotFound)
	case err != nil:
		// Every entry that could be written back was; the rest are listed.
		s.writeClientAPIError(writer, request, http.StatusConflict, "undo_incomplete", err.Error())
	default:
		s.writeClientJSON(writer, http.StatusOK, backup)
	}
}

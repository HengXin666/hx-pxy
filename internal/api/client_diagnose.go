package api

import (
	"fmt"
	"net/http"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
	"github.com/HengXin666/hx-pxy/internal/switchclose"
)

// Closing the old connections on a switch and the staged diagnosis
// (CLIENT_API §3.1, §3.7).

/*
切换节点后断开旧连接; 分阶段诊断慢在哪一段
.agents/notes/implemented/feature/2026-12-20-client-diagnose.md
*/
func (s *Server) handleClientCloseOnSwitch(writer http.ResponseWriter, request *http.Request) {
	// {"mode": "all" | "smart" | "off"}, or the older {"enabled": bool}.
	var body struct {
		Enabled *bool            `json:"enabled"`
		Mode    switchclose.Mode `json:"mode"`
	}
	expected, ok := s.clientRevision(writer, request)
	if !ok || !s.decodeClientBody(writer, request, &body) {
		return
	}
	var err error
	switch {
	case body.Mode != "":
		err = s.client.SetSwitchClose(request.Context(), body.Mode, expected)
	case body.Enabled != nil:
		err = s.client.SetCloseOnSwitch(request.Context(), *body.Enabled, expected)
	default:
		s.writeClientError(writer, request, fmt.Errorf("%w: mode or enabled is required", clientprofile.ErrInvalid))
		return
	}
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeStatus(writer, request)
}

// handleClientDiagnose answers a finished diagnosis; it changes no
// revisioned state, so it takes no If-Match.
func (s *Server) handleClientDiagnose(writer http.ResponseWriter, request *http.Request) {
	var body clientprofile.DiagnoseRequest
	if !s.decodeClientBody(writer, request, &body) {
		return
	}
	result, err := s.client.Diagnose(request.Context(), body)
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeClientJSON(writer, http.StatusOK, result)
}

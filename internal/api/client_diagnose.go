package api

import (
	"net/http"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

// Closing the old connections on a switch and the staged diagnosis
// (CLIENT_API §3.1, §3.7).

/*
切换节点后断开旧连接; 分阶段诊断慢在哪一段
.agents/notes/implemented/feature/2026-12-20-client-diagnose.md
*/
func (s *Server) handleClientCloseOnSwitch(writer http.ResponseWriter, request *http.Request) {
	var body struct {
		Enabled bool `json:"enabled"`
	}
	expected, ok := s.clientRevision(writer, request)
	if !ok || !s.decodeClientBody(writer, request, &body) {
		return
	}
	if err := s.client.SetCloseOnSwitch(request.Context(), body.Enabled, expected); err != nil {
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

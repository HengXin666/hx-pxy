package api

import (
	"net/http"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

// The leak check and strict mode (CLIENT_API §3.11).

// handleClientLeakCheck answers a finished leak check. The check only reads,
// so it takes no If-Match and bumps no revision.
/*
泄露检测: 静态审计 + 经 hx-diag 入口实测, 严格模式开关
.agents/notes/implemented/feature/2026-12-29-client-leak-check-strict-mode.md
*/
func (s *Server) handleClientLeakCheck(writer http.ResponseWriter, request *http.Request) {
	result, err := s.client.LeakCheck(request.Context())
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeClientJSON(writer, http.StatusOK, result)
}

func (s *Server) handleClientStrictMode(writer http.ResponseWriter, request *http.Request) {
	var body clientprofile.StrictMode
	expected, ok := s.clientRevision(writer, request)
	if !ok || !s.decodeClientBody(writer, request, &body) {
		return
	}
	if err := s.client.SetStrictMode(request.Context(), body, expected); err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeStatus(writer, request)
}

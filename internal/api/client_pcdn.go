package api

import "net/http"

// The built-in PCDN block switch (CLIENT_API §3.1).
/*
屏蔽 PCDN 开关: PUT /block-pcdn
.agents/notes/implemented/feature/2026-12-30-client-block-pcdn.md
*/
func (s *Server) handleClientBlockPCDN(writer http.ResponseWriter, request *http.Request) {
	var body struct {
		Enabled bool `json:"enabled"`
	}
	expected, ok := s.clientRevision(writer, request)
	if !ok || !s.decodeClientBody(writer, request, &body) {
		return
	}
	if err := s.client.SetBlockPCDN(request.Context(), body.Enabled, expected); err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeStatus(writer, request)
}

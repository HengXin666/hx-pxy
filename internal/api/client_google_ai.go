package api

import "net/http"

// The built-in Google AI route switch (CLIENT_API §3.1).
/*
Google AI 分流开关: PUT /google-ai-route
.agents/notes/implemented/feature/2027-01-01-google-ai-route.md
*/
func (s *Server) handleClientRouteGoogleAI(writer http.ResponseWriter, request *http.Request) {
	var body struct {
		Enabled bool `json:"enabled"`
	}
	expected, ok := s.clientRevision(writer, request)
	if !ok || !s.decodeClientBody(writer, request, &body) {
		return
	}
	if err := s.client.SetRouteGoogleAI(request.Context(), body.Enabled, expected); err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeStatus(writer, request)
}

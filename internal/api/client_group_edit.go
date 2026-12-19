package api

import (
	"net/http"
)

// 代理 page group removal (CLIENT_API §3.3.1): hide per profile, or delete
// through the active profile's groups layer.

func (s *Server) handleClientHiddenGroups(writer http.ResponseWriter, request *http.Request) {
	hidden, err := s.client.HiddenGroups(request.Context())
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeClientJSON(writer, http.StatusOK, hidden)
}

func (s *Server) handleClientSetGroupHidden(writer http.ResponseWriter, request *http.Request) {
	var body struct {
		Hidden bool `json:"hidden"`
	}
	expected, ok := s.clientRevision(writer, request)
	if !ok || !s.decodeClientBody(writer, request, &body) {
		return
	}
	hidden, err := s.client.SetGroupHidden(request.Context(), request.PathValue("name"), body.Hidden, expected)
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeClientJSON(writer, http.StatusOK, hidden)
}

func (s *Server) handleClientDeleteGroup(writer http.ResponseWriter, request *http.Request) {
	expected, ok := s.clientRevision(writer, request)
	if !ok {
		return
	}
	result, err := s.client.DeleteGroup(request.Context(), request.PathValue("name"), expected)
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeClientJSON(writer, http.StatusOK, result)
}

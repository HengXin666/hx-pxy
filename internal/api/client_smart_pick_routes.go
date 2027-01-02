package api

import (
	"errors"
	"net/http"
)

var errEnabledRequired = errors.New("enabled is required")

// Smart selection (CLIENT_API §3.15, #254): the purpose × region slots, each with its current pick, score
// breakdown, reason and pinned flag; a slot is switched on or off, and a hand pick is unpinned
/*
智能选配: 每个用途 × 地区槽按延迟, 网速, 纯净档打分, 连续两轮好 20% 才换, 手选钉住
.agents/notes/implemented/feature/2027-01-02-smart-pick.md
*/
func (s *Server) smartPickRoutes(mux *http.ServeMux, prefix string) {
	mux.HandleFunc("GET "+prefix+"/smart-pick", s.handleClientSmartPick)
	mux.HandleFunc("PUT "+prefix+"/smart-pick/slots/{id}", s.handleClientSetSmartSlot)
	mux.HandleFunc("POST "+prefix+"/smart-pick/slots/{id}/unpin", s.handleClientUnpinSmartSlot)
}

func (s *Server) handleClientSmartPick(writer http.ResponseWriter, request *http.Request) {
	view, err := s.client.SmartPick(request.Context())
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeClientJSON(writer, http.StatusOK, view)
}

func (s *Server) handleClientSetSmartSlot(writer http.ResponseWriter, request *http.Request) {
	var body struct {
		Enabled *bool `json:"enabled"`
	}
	if !s.decodeClientBody(writer, request, &body) {
		return
	}
	if body.Enabled == nil {
		s.writeClientError(writer, request, invalidRequest(errEnabledRequired))
		return
	}
	slot, err := s.client.SetSmartSlot(request.Context(), request.PathValue("id"), *body.Enabled)
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeClientJSON(writer, http.StatusOK, slot)
}

func (s *Server) handleClientUnpinSmartSlot(writer http.ResponseWriter, request *http.Request) {
	slot, err := s.client.UnpinSmartSlot(request.Context(), request.PathValue("id"))
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeClientJSON(writer, http.StatusOK, slot)
}

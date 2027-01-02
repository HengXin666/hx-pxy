package api

import (
	"errors"
	"net/http"
	"strings"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

// Stored speed results and the automatic sampler (CLIENT_API §3.14, #253); node names go in the query since
// they carry slashes and emoji
func (s *Server) speedRoutes(mux *http.ServeMux, prefix string) {
	mux.HandleFunc("GET "+prefix+"/speed/history", s.handleClientSpeedHistory)
	mux.Handle("POST "+prefix+"/speed/test", s.endsOnShutdown(http.HandlerFunc(s.handleClientTestNodeSpeed)))
	mux.HandleFunc("GET "+prefix+"/speed/sampler", s.handleClientSpeedSampler)
	mux.HandleFunc("PUT "+prefix+"/speed/sampler", s.handleClientSetSpeedSampler)
	mux.HandleFunc("POST "+prefix+"/speed/sampler/run", s.handleClientRunSpeedSampler)
}

var errNodeRequired = errors.New("node is required")

func nodeParam(request *http.Request) (string, error) {
	node := strings.TrimSpace(request.URL.Query().Get("node"))
	if node == "" {
		return "", invalidRequest(errNodeRequired)
	}
	return node, nil
}

func (s *Server) handleClientSpeedHistory(writer http.ResponseWriter, request *http.Request) {
	node, err := nodeParam(request)
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	history, err := s.client.SpeedHistory(request.Context(), node)
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeClientJSON(writer, http.StatusOK, map[string]any{"node": node, "results": history})
}

// handleClientTestNodeSpeed is the board's test now (light unless ?mode=full): it answers when the test ends and
// stores the result
func (s *Server) handleClientTestNodeSpeed(writer http.ResponseWriter, request *http.Request) {
	node, err := nodeParam(request)
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	result, err := s.client.TestNodeSpeed(request.Context(), node, request.URL.Query().Get("mode"))
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeClientJSON(writer, http.StatusOK, result)
}

func (s *Server) handleClientSpeedSampler(writer http.ResponseWriter, request *http.Request) {
	status, err := s.client.SpeedSampler(request.Context())
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeClientJSON(writer, http.StatusOK, status)
}

func (s *Server) handleClientSetSpeedSampler(writer http.ResponseWriter, request *http.Request) {
	var body clientprofile.SpeedSampleUpdate
	if !s.decodeClientBody(writer, request, &body) {
		return
	}
	status, err := s.client.SetSpeedSampler(request.Context(), body)
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeClientJSON(writer, http.StatusOK, status)
}

func (s *Server) handleClientRunSpeedSampler(writer http.ResponseWriter, request *http.Request) {
	s.client.RunSpeedSampler()
	s.handleClientSpeedSampler(writer, request)
}

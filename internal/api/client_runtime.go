package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

var errTooLarge = errors.New("request body is too large")

func (s *Server) handleClientGroups(writer http.ResponseWriter, request *http.Request) {
	groups, err := s.client.Groups(request.Context())
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	if groups == nil {
		groups = []clientprofile.Group{}
	}
	s.writeClientJSON(writer, http.StatusOK, groups)
}

func (s *Server) handleClientSelectGroup(writer http.ResponseWriter, request *http.Request) {
	var body struct {
		Now string `json:"now"`
	}
	expected, ok := s.clientRevision(writer, request)
	if !ok || !s.decodeClientBody(writer, request, &body) {
		return
	}
	group, err := s.client.SelectGroup(request.Context(), request.PathValue("name"), body.Now, expected)
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeClientJSON(writer, http.StatusOK, group)
}

func (s *Server) handleClientGroupDelay(writer http.ResponseWriter, request *http.Request) {
	var body clientprofile.DelayRequest
	if !s.decodeClientBody(writer, request, &body) {
		return
	}
	result, err := s.client.GroupDelay(request.Context(), request.PathValue("name"), body)
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeClientJSON(writer, http.StatusOK, result)
}

func (s *Server) handleClientProxyDelay(writer http.ResponseWriter, request *http.Request) {
	var body clientprofile.DelayRequest
	if !s.decodeClientBody(writer, request, &body) {
		return
	}
	delay, err := s.client.ProxyDelay(request.Context(), request.PathValue("name"), body)
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeClientJSON(writer, http.StatusOK, map[string]int{"delay": delay})
}

func (s *Server) handleClientConnections(writer http.ResponseWriter, request *http.Request) {
	snapshot, err := s.client.Connections(request.Context())
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeClientJSON(writer, http.StatusOK, snapshot)
}

func (s *Server) handleClientCloseConnections(writer http.ResponseWriter, request *http.Request) {
	if err := s.client.CloseConnections(request.Context()); err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeClientNoContent(writer)
}

func (s *Server) handleClientCloseConnection(writer http.ResponseWriter, request *http.Request) {
	if err := s.client.CloseConnection(request.Context(), request.PathValue("id")); err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeClientNoContent(writer)
}

// handleClientTraffic is GET /traffic: the current rate, for pollers that
// cannot read an event stream (the KDE panel widget).
func (s *Server) handleClientTraffic(writer http.ResponseWriter, request *http.Request) {
	traffic, err := s.client.Traffic(request.Context())
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeClientJSON(writer, http.StatusOK, traffic)
}

func (s *Server) handleClientRules(writer http.ResponseWriter, request *http.Request) {
	rules, err := s.client.Rules(request.Context())
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	if rules == nil {
		rules = []clientprofile.Rule{}
	}
	s.writeClientJSON(writer, http.StatusOK, rules)
}

// decodeLargeJSON is decodeJSONBody without its 64 KiB cap; the caller
// bounds the body.
func decodeLargeJSON(body io.Reader, destination any) error {
	decoder := json.NewDecoder(body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(destination); err != nil {
		return err
	}
	if decoder.Decode(&struct{}{}) != io.EOF {
		return errors.New("request body must contain exactly one JSON object")
	}
	return nil
}

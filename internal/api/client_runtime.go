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
	// view=summary: counts instead of members, for groups of thousands (CLIENT_API §3.3.2)
	switch request.URL.Query().Get("view") {
	case "", "full":
		s.writeClientJSON(writer, http.StatusOK, groups)
	case "summary":
		s.writeClientJSON(writer, http.StatusOK, clientprofile.SummarizeGroups(groups))
	default:
		s.writeClientError(writer, request, invalidRequest(errors.New("view must be full or summary")))
	}
}

// handleClientGroupMembers is GET /groups/{name}/members?q=&state=&offset=&limit= (CLIENT_API §3.3.2).
func (s *Server) handleClientGroupMembers(writer http.ResponseWriter, request *http.Request) {
	query := clientprofile.MemberQuery{Search: request.URL.Query().Get("q"), State: request.URL.Query().Get("state")}
	if query.State != "" && query.State != "alive" && query.State != "dead" {
		s.writeClientError(writer, request, invalidRequest(errors.New("state must be alive or dead")))
		return
	}
	var err error
	if query.Limit, err = parseIntegerQuery(request, "limit", 200, 1, 1000); err != nil {
		s.writeClientError(writer, request, invalidRequest(err))
		return
	}
	if query.Offset, err = parseIntegerQuery(request, "offset", 0, 0, 10_000_000); err != nil {
		s.writeClientError(writer, request, invalidRequest(err))
		return
	}
	groups, err := s.client.Groups(request.Context())
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	name := request.PathValue("name")
	for _, group := range groups {
		if group.Name == name {
			s.writeClientJSON(writer, http.StatusOK, clientprofile.PageMembers(group, query))
			return
		}
	}
	s.writeClientError(writer, request, clientprofile.ErrNotFound)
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

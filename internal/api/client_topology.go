package api

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

// Rule routing topology (CLIENT_API §3.4.3) and user node groups (§3.4.4).

/*
规则路由拓扑: 列出全部规则与去向, 改规则目标, 自建节点组
.agents/notes/implemented/feature/2027-01-02-rule-topology.md
*/
func (s *Server) topologyRoutes(mux *http.ServeMux, p string) {
	mux.HandleFunc("GET "+p+"/topology", s.handleClientTopology)
	mux.HandleFunc("PUT "+p+"/topology/rules/target", s.handleClientRetargetRule)
	mux.HandleFunc("GET "+p+"/node-groups", s.handleClientNodeGroups)
	mux.HandleFunc("PUT "+p+"/node-groups/{name}", s.handleClientPutNodeGroup)
	mux.HandleFunc("DELETE "+p+"/node-groups/{name}", s.handleClientDeleteNodeGroup)
}

func (s *Server) handleClientTopology(writer http.ResponseWriter, request *http.Request) {
	query := request.URL.Query()
	parsed := clientprofile.TopologyQuery{
		Q: query.Get("q"), Target: query.Get("target"), Kind: query.Get("kind"),
		HitOnly: truthy(query.Get("hit")), EditedOnly: truthy(query.Get("edited")),
	}
	for name, field := range map[string]*int{"offset": &parsed.Offset, "limit": &parsed.Limit} {
		if raw := query.Get(name); raw != "" {
			value, err := strconv.Atoi(raw)
			if err != nil {
				s.writeClientError(writer, request, invalidRequest(err))
				return
			}
			*field = value
		}
	}
	topology, err := s.client.Topology(request.Context(), parsed)
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeClientJSON(writer, http.StatusOK, topology)
}

func truthy(value string) bool {
	value = strings.ToLower(strings.TrimSpace(value))
	return value == "1" || value == "true"
}

func (s *Server) handleClientRetargetRule(writer http.ResponseWriter, request *http.Request) {
	var body struct {
		Rule   string `json:"rule"`
		Target string `json:"target"`
	}
	expected, ok := s.clientRevision(writer, request)
	if !ok || !s.decodeClientBody(writer, request, &body) {
		return
	}
	result, err := s.client.RetargetRule(request.Context(), body.Rule, body.Target, expected)
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeClientJSON(writer, http.StatusOK, result)
}

func (s *Server) handleClientNodeGroups(writer http.ResponseWriter, request *http.Request) {
	groups, err := s.client.NodeGroups(request.Context())
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeClientJSON(writer, http.StatusOK, groups)
}

func (s *Server) handleClientPutNodeGroup(writer http.ResponseWriter, request *http.Request) {
	var body clientprofile.NodeGroup
	expected, ok := s.clientRevision(writer, request)
	if !ok {
		return
	}
	// up to 10000 member names do not fit the generic 64 KiB JSON cap
	request.Body = http.MaxBytesReader(writer, request.Body, maxEnhancementBody)
	if err := decodeLargeJSON(request.Body, &body); err != nil {
		s.writeClientError(writer, request, invalidRequest(err))
		return
	}
	if body.Name != "" && body.Name != request.PathValue("name") {
		s.writeAPIError(writer, request, http.StatusBadRequest, "invalid_request", "body name differs from the path")
		return
	}
	body.Name = request.PathValue("name")
	group, err := s.client.PutNodeGroup(request.Context(), body, expected)
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeClientJSON(writer, http.StatusOK, group)
}

func (s *Server) handleClientDeleteNodeGroup(writer http.ResponseWriter, request *http.Request) {
	expected, ok := s.clientRevision(writer, request)
	if !ok {
		return
	}
	if err := s.client.DeleteNodeGroup(request.Context(), request.PathValue("name"), expected); err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	writer.WriteHeader(http.StatusNoContent)
}

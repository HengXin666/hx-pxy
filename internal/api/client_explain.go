package api

import (
	"net/http"
	"strings"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

// handleClientExplain is GET /explain?host=<host or URL>[&probe=0]: which
// rule, group chain and exit node the host takes now (CLIENT_API §3.8); the
// same answer as the MCP tool explain_route. It changes nothing, so it takes
// no If-Match.
func (s *Server) handleClientExplain(writer http.ResponseWriter, request *http.Request) {
	query := request.URL.Query()
	probe := strings.TrimSpace(query.Get("probe"))
	result, err := s.client.ExplainRoute(request.Context(), clientprofile.ExplainRequest{
		Host: query.Get("host"), NoProbe: probe == "0" || strings.EqualFold(probe, "false"),
	})
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeClientJSON(writer, http.StatusOK, result)
}

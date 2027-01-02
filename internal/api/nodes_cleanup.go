package api

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/HengXin666/hx-pxy/internal/node"
)

/*
死节点报告的只读演练接口
.agents/notes/implemented/feature/2027-01-02-node-dead-cleanup.md
*/
func (s *Server) handleNodeCleanupPlan(writer http.ResponseWriter, request *http.Request) {
	if request.Method != http.MethodGet {
		methodNotAllowed(writer, request, http.MethodGet)
		return
	}
	var criteria node.CleanupCriteria
	query := request.URL.Query()
	if text := strings.TrimSpace(query.Get("min_failures")); text != "" {
		value, err := strconv.Atoi(text)
		if err != nil {
			s.writeAPIError(writer, request, http.StatusUnprocessableEntity, "validation_failed", "min_failures must be an integer")
			return
		}
		criteria.MinFailures = value
	}
	deadFor, err := node.ParseCleanupDeadFor(query.Get("dead_for"))
	if err != nil {
		s.handleError(writer, request, err)
		return
	}
	criteria.DeadFor = deadFor
	plan, err := s.nodes.CleanupPlan(request.Context(), criteria)
	if err != nil {
		s.handleError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusOK, plan)
}

package api

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/HengXin666/hx-pxy/internal/node"
)

// cleanupConfirmBodyLimit fits a confirm naming every entry a plan may hold.
const cleanupConfirmBodyLimit = 256 << 10

// cleanupPlanBody is the optional JSON body of POST cleanup-plan.
type cleanupPlanBody struct {
	MinFailures int    `json:"min_failures"`
	DeadFor     string `json:"dead_for"`
}

/*
死节点清理: GET 只读演练, POST 出带 plan_id 的计划, confirm 执行, 墓碑可撤销
.agents/notes/implemented/feature/2027-01-02-node-dead-cleanup.md
*/
func (s *Server) handleNodeCleanupPlan(writer http.ResponseWriter, request *http.Request) {
	if request.Method != http.MethodGet && request.Method != http.MethodPost {
		methodNotAllowed(writer, request, http.MethodGet, http.MethodPost)
		return
	}
	query := request.URL.Query()
	minFailures, deadForText := strings.TrimSpace(query.Get("min_failures")), query.Get("dead_for")
	if request.Method == http.MethodPost {
		var body cleanupPlanBody
		if err := decodeJSONBody(writer, request, &body); err != nil {
			s.writeAPIError(writer, request, http.StatusBadRequest, "invalid_request", err.Error())
			return
		}
		if body.MinFailures != 0 {
			minFailures = strconv.Itoa(body.MinFailures)
		}
		if body.DeadFor != "" {
			deadForText = body.DeadFor
		}
	}
	var criteria node.CleanupCriteria
	if minFailures != "" {
		value, err := strconv.Atoi(minFailures)
		if err != nil {
			s.writeAPIError(writer, request, http.StatusUnprocessableEntity, "validation_failed", "min_failures must be an integer")
			return
		}
		criteria.MinFailures = value
	}
	deadFor, err := node.ParseCleanupDeadFor(deadForText)
	if err != nil {
		s.handleError(writer, request, err)
		return
	}
	criteria.DeadFor = deadFor
	var plan node.CleanupPlan
	if request.Method == http.MethodPost {
		plan, err = s.nodes.CreateCleanupPlan(request.Context(), criteria)
	} else {
		plan, err = s.nodes.CleanupPlan(request.Context(), criteria)
	}
	if err != nil {
		s.handleError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusOK, plan)
}

// handleNodeCleanupRoutes serves cleanup/{planId}/confirm, tombstones and
// tombstones/{nodeId}/restore; it answers false for any other path.
func (s *Server) handleNodeCleanupRoutes(writer http.ResponseWriter, request *http.Request, parts []string) bool {
	switch {
	case len(parts) == 3 && parts[0] == "cleanup" && parts[2] == "confirm":
		if request.Method != http.MethodPost {
			methodNotAllowed(writer, request, http.MethodPost)
			return true
		}
		var body node.CleanupConfirmRequest
		if err := decodeJSONBodyWithLimit(writer, request, &body, cleanupConfirmBodyLimit); err != nil {
			s.writeAPIError(writer, request, http.StatusBadRequest, "invalid_request", err.Error())
			return true
		}
		result, err := s.nodes.ConfirmCleanup(request.Context(), parts[1], body)
		if err != nil {
			s.handleError(writer, request, err)
			return true
		}
		writeJSON(writer, http.StatusOK, result)
		return true
	case len(parts) == 1 && parts[0] == "tombstones":
		if request.Method != http.MethodGet {
			methodNotAllowed(writer, request, http.MethodGet)
			return true
		}
		limit, err := parseIntegerQuery(request, "limit", 200, 1, 1000)
		if err != nil {
			s.writeAPIError(writer, request, http.StatusUnprocessableEntity, "validation_failed", err.Error())
			return true
		}
		offset, err := parseIntegerQuery(request, "offset", 0, 0, 1_000_000)
		if err != nil {
			s.writeAPIError(writer, request, http.StatusUnprocessableEntity, "validation_failed", err.Error())
			return true
		}
		items, err := s.nodes.Tombstones(request.Context(), limit, offset)
		if err != nil {
			s.handleError(writer, request, err)
			return true
		}
		writeJSON(writer, http.StatusOK, map[string]any{"items": items})
		return true
	case len(parts) == 3 && parts[0] == "tombstones" && parts[2] == "restore":
		if request.Method != http.MethodPost {
			methodNotAllowed(writer, request, http.MethodPost)
			return true
		}
		result, err := s.nodes.RestoreTombstone(request.Context(), parts[1])
		if err != nil {
			s.handleError(writer, request, err)
			return true
		}
		writeJSON(writer, http.StatusOK, result)
		return true
	}
	return false
}

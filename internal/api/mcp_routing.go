package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"
	"unicode/utf8"

	"github.com/HengXin666/hx-pxy/internal/routingrules"
)

// The MCP endpoint (/api/v1/mcp, streamable HTTP, one JSON-RPC request per
// POST). Tools come from a table: the routing tools when routing rules are
// served (this file), the client tools when the client layer is
// (mcp_client_tools.go). Authentication is that of any /api/v1/* route, the
// local token included (local_auth.go); with the client layer it is never
// open before setup (auth.go), the client API's rule.

// mcpPath is the endpoint, advertised in system/info.
const mcpPath = "/api/v1/mcp"

// mcpMaxText bounds one tool answer; a longer one is cut with a note, so a
// caller's context never takes an unbounded dump.
const mcpMaxText = 48 << 10

// mcpProtocolVersions are the revisions this endpoint speaks; initialize
// answers the client's when it is one of them, else the first.
var mcpProtocolVersions = []string{"2024-11-05", "2025-03-26", "2025-06-18"}

// mcpTool is one tool: its schema for tools/list and its call. ReadOnly
// tools change nothing the owner configured; the others say so in their
// description and annotations.
type mcpTool struct {
	Name        string
	Title       string
	Description string
	Properties  map[string]any
	Required    []string
	ReadOnly    bool
	Call        func(ctx context.Context, arguments map[string]any) (any, error)
}

// handleRoutingMCP is the MCP endpoint for the three routing operations the
// YAML issue requires: apply_rules, routing_groups and get_rules, and for the
// client tools. They call the same services as the HTTP API, including
// apply-and-rollback.
/*
YAML 路由是意图层, 翻译进现有规则而不是第二套编译器
.agents/notes/implemented/feature/2026-10-18-yaml-routing-intent.md
*/
func (s *Server) handleRoutingMCP(writer http.ResponseWriter, request *http.Request) {
	if request.Method != http.MethodPost {
		methodNotAllowed(writer, request, http.MethodPost)
		return
	}
	request.Body = http.MaxBytesReader(writer, request.Body, 64<<10)
	raw, err := io.ReadAll(request.Body)
	if err != nil {
		if s.writeMCPTooLarge(writer, request, err) {
			return
		}
		writeMCPError(writer, nil, -32700, "request body could not be read")
		return
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	var call mcpRequest
	if err := decoder.Decode(&call); err != nil {
		writeMCPError(writer, nil, -32700, "request body is not JSON")
		return
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		writeMCPError(writer, call.ID, -32700, "request body must contain exactly one JSON value")
		return
	}
	if call.JSONRPC != "2.0" || call.Method == "" {
		writeMCPError(writer, call.ID, -32600, "invalid JSON-RPC request")
		return
	}
	if call.ID == nil {
		writer.WriteHeader(http.StatusAccepted)
		return
	}
	switch call.Method {
	case "initialize":
		result := map[string]any{
			"protocolVersion": negotiateMCPVersion(call.Params),
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "hx-pxy", "version": s.mcpVersion()},
		}
		if s.client != nil {
			result["instructions"] = mcpClientInstructions
		}
		writeMCPResult(writer, call.ID, result)
	case "ping":
		writeMCPResult(writer, call.ID, map[string]any{})
	case "tools/list":
		tools := s.mcpTools()
		listed := make([]map[string]any, 0, len(tools))
		for _, tool := range tools {
			listed = append(listed, tool.listing())
		}
		writeMCPResult(writer, call.ID, map[string]any{"tools": listed})
	case "tools/call":
		s.callMCPTool(writer, request, call)
	default:
		writeMCPError(writer, call.ID, -32601, "method not found")
	}
}

func negotiateMCPVersion(params map[string]any) string {
	asked, _ := params["protocolVersion"].(string)
	for _, version := range mcpProtocolVersions {
		if version == asked {
			return version
		}
	}
	return mcpProtocolVersions[0]
}

func (s *Server) mcpVersion() string {
	if s.systemInfo != nil && s.systemInfo.Version != "" {
		return s.systemInfo.Version
	}
	return "1"
}

// mcpTools is the tool table of this daemon.
func (s *Server) mcpTools() []mcpTool {
	tools := s.routingMCPTools()
	if s.client != nil {
		tools = append(tools, s.clientMCPTools()...)
	}
	return tools
}

func (tool mcpTool) listing() map[string]any {
	properties := tool.Properties
	if properties == nil {
		properties = map[string]any{}
	}
	schema := map[string]any{"type": "object", "properties": properties}
	if len(tool.Required) > 0 {
		schema["required"] = tool.Required
	}
	return map[string]any{
		"name": tool.Name, "title": tool.Title, "description": tool.Description, "inputSchema": schema,
		"annotations": map[string]any{
			"title": tool.Title, "readOnlyHint": tool.ReadOnly, "destructiveHint": false,
			"idempotentHint": tool.ReadOnly, "openWorldHint": false,
		},
	}
}

func (s *Server) callMCPTool(writer http.ResponseWriter, request *http.Request, call mcpRequest) {
	name, _ := call.Params["name"].(string)
	arguments, _ := call.Params["arguments"].(map[string]any)
	if arguments == nil {
		arguments = map[string]any{}
	}
	var tool *mcpTool
	for _, candidate := range s.mcpTools() {
		if candidate.Name == name {
			tool = &candidate
			break
		}
	}
	if tool == nil {
		writeMCPError(writer, call.ID, -32602, "unknown tool")
		return
	}
	s.mcpLastCall.Store(time.Now().UnixMilli())
	value, err := tool.Call(request.Context(), arguments)
	if err != nil {
		writeMCPResult(writer, call.ID, map[string]any{
			"content": []map[string]any{{"type": "text", "text": s.mcpErrorText(request, err)}},
			"isError": true,
		})
		return
	}
	text, ok := value.(string)
	if !ok {
		encoded, _ := json.Marshal(value)
		text = string(encoded)
	}
	writeMCPResult(writer, call.ID, map[string]any{
		"content": []map[string]any{{"type": "text", "text": boundMCPText(text)}},
		"isError": false,
	})
}

// boundMCPText cuts an answer at mcpMaxText on a rune boundary.
func boundMCPText(text string) string {
	if len(text) <= mcpMaxText {
		return text
	}
	cut := mcpMaxText
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut] + "\n…(输出超过 48 KiB 已截断; 用 limit / q 缩小范围)"
}

// mcpErrorText is what a failed call tells the caller: the safe message of
// a known error, else a generic one (the cause goes to the log).
func (s *Server) mcpErrorText(request *http.Request, err error) string {
	var safe mcpError
	if errors.As(err, &safe) || errors.Is(err, routingrules.ErrInvalid) {
		return err.Error()
	}
	if text, known := clientMCPErrorText(err); known {
		return text
	}
	s.logger.ErrorContext(request.Context(), "MCP tool failed", "request_id", requestID(request), "error", err)
	return "operation failed"
}

func (s *Server) routingMCPTools() []mcpTool {
	if s.routingRules == nil && s.proxyGroups == nil {
		return nil
	}
	groups := mcpTool{
		Name: "routing_groups", Title: "路由可用的代理组",
		Description: "[只读] List proxy groups (id, name, enabled) that routing rules may target, the same set as GET /api/v1/proxy-groups.",
		ReadOnly:    true, Call: s.mcpRoutingGroups,
	}
	tools := []mcpTool{
		{
			Name: "apply_rules", Title: "应用路由规则",
			Description: "[写入: 替换路由规则并热重载] Replace routing rules from a YAML intent document. Uses the same validation, hot reload and rollback as POST /api/v1/routing-rules/apply.",
			Properties:  map[string]any{"yaml": map[string]any{"type": "string"}}, Required: []string{"yaml"},
			Call: s.mcpApplyRules,
		},
		groups,
		{
			Name: "get_rules", Title: "读取路由规则",
			Description: "[只读] Read the routing rules currently stored, including default and applies_to.",
			ReadOnly:    true, Call: s.mcpGetRules,
		},
	}
	// Without the client layer list_groups keeps its old meaning; with it the
	// name belongs to the running groups (mcp_client_tools.go).
	if s.client == nil {
		legacy := groups
		legacy.Name = "list_groups"
		tools = append(tools, legacy)
	}
	return tools
}

func (s *Server) mcpApplyRules(ctx context.Context, arguments map[string]any) (any, error) {
	yamlText, _ := arguments["yaml"].(string)
	if s.routingRules == nil {
		return nil, errMCP("routing rules are not configured")
	}
	return s.routingRules.ApplyYAML(ctx, yamlText)
}

func (s *Server) mcpGetRules(ctx context.Context, _ map[string]any) (any, error) {
	if s.routingRules == nil {
		return nil, errMCP("routing rules are not configured")
	}
	return s.routingRules.Get(ctx)
}

func (s *Server) mcpRoutingGroups(ctx context.Context, _ map[string]any) (any, error) {
	if s.proxyGroups == nil {
		return nil, errMCP("proxy groups are not configured")
	}
	items, err := s.listProxyGroups(ctx, nil)
	if err != nil {
		return nil, err
	}
	listed := make([]map[string]any, 0, len(items))
	for _, item := range items {
		listed = append(listed, map[string]any{"id": item.ID, "name": item.Name, "enabled": item.Enabled})
	}
	return map[string]any{"items": listed}, nil
}

type mcpRequest struct {
	JSONRPC string         `json:"jsonrpc"`
	ID      any            `json:"id"`
	Method  string         `json:"method"`
	Params  map[string]any `json:"params"`
}

type mcpError string

func errMCP(text string) error { return mcpError(text) }

func (err mcpError) Error() string { return string(err) }

func (s *Server) writeMCPTooLarge(writer http.ResponseWriter, request *http.Request, err error) bool {
	var tooLarge *http.MaxBytesError
	if !errors.As(err, &tooLarge) {
		return false
	}
	s.writeAPIError(writer, request, http.StatusRequestEntityTooLarge, "payload_too_large", "json body is larger than 64KiB")
	return true
}

func writeMCPResult(writer http.ResponseWriter, id any, result any) {
	writeJSON(writer, http.StatusOK, map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
}

func writeMCPError(writer http.ResponseWriter, id any, code int, message string) {
	writeJSON(writer, http.StatusOK, map[string]any{
		"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": code, "message": message},
	})
}

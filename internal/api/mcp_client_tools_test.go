package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/HengXin666/hx-pxy/internal/auth"
	"github.com/HengXin666/hx-pxy/internal/clientprofile"
	"github.com/HengXin666/hx-pxy/internal/secret"
	"github.com/HengXin666/hx-pxy/internal/store"
)

// bigDataplane is clientDataplane with thousands of groups, members and
// connections, to prove every MCP answer stays bounded.
type bigDataplane struct {
	clientDataplane
	groups      []clientprofile.Group
	connections []clientprofile.Connection
}

func (d *bigDataplane) ClientGroups(context.Context) ([]clientprofile.Group, error) {
	return d.groups, nil
}

func (d *bigDataplane) Connections(context.Context) (clientprofile.ConnectionsSnapshot, error) {
	return clientprofile.ConnectionsSnapshot{Items: d.connections}, nil
}

func newBigDataplane() *bigDataplane {
	members := make([]clientprofile.GroupMember, 6000)
	for index := range members {
		members[index] = clientprofile.GroupMember{Name: fmt.Sprintf("节点-%04d", index), Type: "vless",
			Delay: 6000 - index, Alive: index%3 != 0}
	}
	groups := []clientprofile.Group{{Name: "GLOBAL", Type: "select", Now: "节点-0001", All: members}}
	for index := 0; index < 400; index++ {
		groups = append(groups, clientprofile.Group{Name: fmt.Sprintf("组-%03d", index), Type: "select", All: members[:2]})
	}
	connections := make([]clientprofile.Connection, 500)
	for index := range connections {
		connections[index] = clientprofile.Connection{ID: fmt.Sprint(index), Host: fmt.Sprintf("h%d.example.com", index),
			Chains: []string{"节点-0001", "GLOBAL"}, Start: time.Unix(int64(index), 0)}
	}
	return &bigDataplane{groups: groups, connections: connections}
}

func newMCPTestServer(t *testing.T, dataplane clientprofile.Dataplane) http.Handler {
	t.Helper()
	database, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "mcp.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	box, err := secret.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	service, err := clientprofile.NewService(database, box, clientprofile.WithDataplane(dataplane))
	if err != nil {
		t.Fatal(err)
	}
	server, err := NewServer(&stubBundleService{}, slog.New(slog.NewTextHandler(io.Discard, nil)),
		WithClient(service, testClientToken), WithSystemInfo(SystemInfo{Application: "HX-Pxy", Version: "v9.9.9"}))
	if err != nil {
		t.Fatal(err)
	}
	return server.Handler()
}

type mcpReply struct {
	Result struct {
		Tools []struct {
			Name        string         `json:"name"`
			Description string         `json:"description"`
			InputSchema map[string]any `json:"inputSchema"`
			Annotations struct {
				ReadOnly bool `json:"readOnlyHint"`
			} `json:"annotations"`
		} `json:"tools"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		IsError         bool   `json:"isError"`
		ProtocolVersion string `json:"protocolVersion"`
		Instructions    string `json:"instructions"`
	} `json:"result"`
	Error *struct {
		Code int `json:"code"`
	} `json:"error"`
}

func mcpCall(t *testing.T, handler http.Handler, method string, params any) mcpReply {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	recorder := clientRequest(t, handler, http.MethodPost, "/api/v1/mcp", string(body), nil)
	if recorder.Code != http.StatusOK {
		t.Fatalf("%s: HTTP %d %s", method, recorder.Code, recorder.Body.String())
	}
	var reply mcpReply
	if err := json.Unmarshal(recorder.Body.Bytes(), &reply); err != nil {
		t.Fatalf("%s: %v in %s", method, err, recorder.Body.String())
	}
	return reply
}

// mcpTool calls one tool and decodes its JSON text into out (when non-nil).
func mcpToolCall(t *testing.T, handler http.Handler, name string, arguments map[string]any, out any) mcpReply {
	t.Helper()
	reply := mcpCall(t, handler, "tools/call", map[string]any{"name": name, "arguments": arguments})
	if reply.Error != nil || len(reply.Result.Content) != 1 {
		t.Fatalf("%s: reply %+v", name, reply)
	}
	if out != nil && !reply.Result.IsError {
		if err := json.Unmarshal([]byte(reply.Result.Content[0].Text), out); err != nil {
			t.Fatalf("%s: %v in %s", name, err, reply.Result.Content[0].Text)
		}
	}
	return reply
}

func TestMCPListsClientToolsWithReadWriteMarks(t *testing.T) {
	handler := newMCPTestServer(t, &clientDataplane{})
	initialized := mcpCall(t, handler, "initialize", map[string]any{"protocolVersion": "2025-06-18"})
	if initialized.Result.ProtocolVersion != "2025-06-18" || !strings.Contains(initialized.Result.Instructions, "explain_route") {
		t.Fatalf("initialize = %+v", initialized.Result)
	}
	reply := mcpCall(t, handler, "tools/list", nil)
	writes := map[string]bool{"select": true, "set_mode": true}
	want := []string{"status", "explain_route", "list_groups", "group_members", "select", "set_mode", "test_delay", "connections", "diagnose"}
	got := map[string]bool{}
	for _, tool := range reply.Result.Tools {
		got[tool.Name] = true
		if tool.InputSchema["type"] != "object" || tool.Description == "" {
			t.Fatalf("tool %s has no schema or description: %+v", tool.Name, tool)
		}
		if writes[tool.Name] != !tool.Annotations.ReadOnly {
			t.Fatalf("tool %s readOnlyHint = %v", tool.Name, tool.Annotations.ReadOnly)
		}
		mark := "[只读"
		if writes[tool.Name] {
			mark = "[写入"
		}
		if !strings.HasPrefix(tool.Description, mark) {
			t.Fatalf("tool %s description must open with %s: %q", tool.Name, mark, tool.Description)
		}
	}
	for _, name := range want {
		if !got[name] {
			t.Fatalf("tools/list lacks %s: %v", name, got)
		}
	}
	if got["apply_rules"] {
		t.Fatal("routing tools are listed only when routing rules are served")
	}
	if unknown := mcpCall(t, handler, "tools/call", map[string]any{"name": "stop_mihomo"}); unknown.Error == nil || unknown.Error.Code != -32602 {
		t.Fatalf("unknown tool = %+v", unknown)
	}
}

func TestMCPExplainRouteAndTheRESTTwin(t *testing.T) {
	handler := newMCPTestServer(t, &clientDataplane{})
	var explained clientprofile.RouteExplanation
	mcpToolCall(t, handler, "explain_route", map[string]any{"host": "https://www.bilibili.com/video", "probe": false}, &explained)
	if explained.Host != "www.bilibili.com" || explained.Rule == nil || explained.Rule.Index != 1 || explained.Exit != "DIRECT" ||
		explained.Verdict != clientprofile.RouteDirect || !strings.Contains(explained.Summary, "直连") {
		t.Fatalf("explain_route = %+v", explained)
	}
	if reply := mcpToolCall(t, handler, "explain_route", map[string]any{}, nil); !reply.Result.IsError ||
		!strings.HasPrefix(reply.Result.Content[0].Text, "invalid_request") {
		t.Fatalf("missing host = %+v", reply.Result)
	}

	recorder := clientRequest(t, handler, http.MethodGet, "/api/v1/client/explain?host=www.bilibili.com&probe=0", "", nil)
	var rest clientprofile.RouteExplanation
	if recorder.Code != http.StatusOK || json.Unmarshal(recorder.Body.Bytes(), &rest) != nil || rest.Summary != explained.Summary {
		t.Fatalf("GET /explain = %d %s", recorder.Code, recorder.Body.String())
	}
	if recorder := clientRequest(t, handler, http.MethodGet, "/api/v1/client/explain", "", nil); recorder.Code != http.StatusBadRequest ||
		clientErrorCode(t, recorder) != "invalid_request" {
		t.Fatalf("GET /explain without host = %d %s", recorder.Code, recorder.Body.String())
	}
}

func TestMCPAnswersStayBounded(t *testing.T) {
	handler := newMCPTestServer(t, newBigDataplane())

	var groups struct {
		Total, Matched int
		Items          []map[string]any
		Truncated      string
	}
	mcpToolCall(t, handler, "list_groups", map[string]any{"limit": 100000}, &groups)
	if groups.Total != 401 || len(groups.Items) != mcpGroupsMax || groups.Truncated == "" {
		t.Fatalf("list_groups: total %d items %d truncated %q", groups.Total, len(groups.Items), groups.Truncated)
	}
	if global := groups.Items[0]; global["members"] != float64(6000) || global["alive"] != float64(4000) || global["all"] != nil {
		t.Fatalf("GLOBAL summary = %v (members are counted, never listed)", global)
	}

	var page struct {
		Total, Matched int
		Items          []clientprofile.GroupMember
		NextCursor     string `json:"next_cursor"`
	}
	reply := mcpToolCall(t, handler, "group_members", map[string]any{"name": "GLOBAL"}, &page)
	if page.Total != 6000 || len(page.Items) != mcpMembersDefault || page.NextCursor != "50" || len(reply.Result.Content[0].Text) > 8<<10 {
		t.Fatalf("group_members page: total %d items %d next %q bytes %d", page.Total, len(page.Items), page.NextCursor, len(reply.Result.Content[0].Text))
	}
	page.NextCursor = ""
	mcpToolCall(t, handler, "group_members", map[string]any{"name": "GLOBAL", "alive_only": true, "sort": "delay", "limit": 5000, "cursor": "3990"}, &page)
	if page.Matched != 4000 || len(page.Items) != 10 || page.NextCursor != "" || page.Items[0].Delay > page.Items[9].Delay {
		t.Fatalf("last sorted page: matched %d items %d next %q", page.Matched, len(page.Items), page.NextCursor)
	}

	var connections struct {
		Total, Matched int
		Items          []map[string]any
		Truncated      string
	}
	mcpToolCall(t, handler, "connections", nil, &connections)
	if connections.Total != 500 || len(connections.Items) != mcpConnectionsDefault || connections.Truncated == "" ||
		connections.Items[0]["host"] != "h499.example.com" {
		t.Fatalf("connections: %d items, first %v", len(connections.Items), connections.Items[0])
	}
	mcpToolCall(t, handler, "connections", map[string]any{"host": "h12.", "limit": 3}, &connections)
	if connections.Matched != 1 || len(connections.Items) != 1 {
		t.Fatalf("filtered connections = %+v", connections)
	}

	long := strings.Repeat("节", mcpMaxText)
	if cut := boundMCPText(long); len(cut) > mcpMaxText+200 || !utf8.ValidString(cut) || !strings.Contains(cut, "截断") {
		t.Fatalf("boundMCPText: %d bytes, valid %v", len(cut), utf8.ValidString(cut))
	}
}

func TestMCPWritesRespectTheRevision(t *testing.T) {
	handler := newMCPTestServer(t, &clientDataplane{})
	var status struct {
		Mode     string
		Revision uint64
		Version  string
	}
	mcpToolCall(t, handler, "status", nil, &status)
	if status.Mode != "rule" || status.Version != "v9.9.9" {
		t.Fatalf("status = %+v", status)
	}
	stale := mcpToolCall(t, handler, "set_mode", map[string]any{"mode": "global", "revision": status.Revision + 7}, nil)
	if !stale.Result.IsError || !strings.HasPrefix(stale.Result.Content[0].Text, "revision_conflict") {
		t.Fatalf("stale revision = %+v", stale.Result)
	}
	var changed struct {
		Mode     string
		Revision uint64
	}
	mcpToolCall(t, handler, "set_mode", map[string]any{"mode": "global", "revision": status.Revision}, &changed)
	if changed.Mode != "global" || changed.Revision == status.Revision {
		t.Fatalf("set_mode = %+v", changed)
	}
	if bad := mcpToolCall(t, handler, "select", map[string]any{"group": "没有这个组", "node": "x"}, nil); !bad.Result.IsError {
		t.Fatalf("select on a missing group = %+v", bad.Result)
	}
}

func TestMCPIsAdvertisedAndTakesTheLocalToken(t *testing.T) {
	_, handler := newUnifiedTestServer(t, false)
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	if got := localRequest(t, handler, http.MethodPost, "/api/v1/mcp", body, "", nil); got.Code != http.StatusUnauthorized {
		t.Fatalf("MCP without a credential: %d", got.Code)
	}
	if got := localRequest(t, handler, http.MethodPost, "/api/v1/mcp", body, testClientToken, nil); got.Code != http.StatusOK ||
		!strings.Contains(got.Body.String(), "explain_route") {
		t.Fatalf("MCP with the local token: %d %s", got.Code, got.Body)
	}
	call := `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"status"}}`
	if got := localRequest(t, handler, http.MethodPost, "/api/v1/mcp", call, testClientToken, nil); got.Code != http.StatusOK {
		t.Fatalf("status call: %d %s", got.Code, got.Body)
	}
	info := localRequest(t, handler, http.MethodGet, "/api/v1/system/info", "", "", nil)
	var decoded struct {
		MCP struct {
			URL, Auth, TokenFile, LastCallAt string
		}
	}
	if err := json.Unmarshal(info.Body.Bytes(), &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.MCP.URL != "http://example.com/api/v1/mcp" || decoded.MCP.Auth != "bearer" ||
		decoded.MCP.TokenFile != "/data/client-token" || decoded.MCP.LastCallAt == "" {
		t.Fatalf("system/info mcp = %+v", decoded.MCP)
	}
	if strings.Contains(info.Body.String(), testClientToken) {
		t.Fatal("system/info must never carry the token")
	}
}

// Before the administrator exists /api/v1/* is open on loopback, but MCP with
// the client tools keeps the client API's rule: the local token or nothing.
func TestMCPTakesTheLocalTokenBeforeSetup(t *testing.T) {
	root := t.TempDir()
	database, err := store.Open(context.Background(), filepath.Join(root, "presetup.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	box, err := secret.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	authService, err := auth.NewService(database, filepath.Join(root, "admin-setup-token"), logger, box)
	if err != nil {
		t.Fatal(err)
	}
	client, err := clientprofile.NewService(database, box, clientprofile.WithDataplane(&clientDataplane{}))
	if err != nil {
		t.Fatal(err)
	}
	server, err := NewServer(&stubBundleService{}, logger, WithAuth(authService), WithClient(client, testClientToken),
		WithSystemInfo(SystemInfo{Application: "HX-Pxy", Version: "test", Profile: "client"}))
	if err != nil {
		t.Fatal(err)
	}
	handler := server.Handler()
	call := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"set_mode","arguments":{"mode":"global"}}}`
	if got := localRequest(t, handler, http.MethodPost, "/api/v1/mcp", call, "", nil); got.Code != http.StatusUnauthorized {
		t.Fatalf("MCP before setup without the token: %d %s", got.Code, got.Body)
	}
	if got := localRequest(t, handler, http.MethodPost, "/api/v1/mcp", call, "wrong", nil); got.Code != http.StatusUnauthorized {
		t.Fatalf("MCP before setup with a wrong token: %d", got.Code)
	}
	list := `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`
	if got := localRequest(t, handler, http.MethodPost, "/api/v1/mcp", list, testClientToken, nil); got.Code != http.StatusOK {
		t.Fatalf("MCP before setup with the local token: %d %s", got.Code, got.Body)
	}
}

package api

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
	"github.com/HengXin666/hx-pxy/internal/secret"
	"github.com/HengXin666/hx-pxy/internal/store"
)

const testClientToken = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// clientDataplane is a data plane that accepts everything.
type clientDataplane struct{ validateErr error }

func (d *clientDataplane) ApplyClient(context.Context) error { return nil }
func (d *clientDataplane) ValidateClient(context.Context, clientprofile.Document) error {
	return d.validateErr
}
func (d *clientDataplane) ClientStatus() clientprofile.DataplaneStatus {
	return clientprofile.DataplaneStatus{Running: true, Version: "test"}
}
func (d *clientDataplane) TUNAvailability(context.Context) clientprofile.TUNAvailability {
	return clientprofile.TUNAvailability{Reason: clientprofile.TUNReasonForeignTUN, Foreign: []string{"Meta"}}
}
func (d *clientDataplane) ClientGroups(context.Context) ([]clientprofile.Group, error) {
	return []clientprofile.Group{{Name: "节点选择", Type: "select", All: []clientprofile.GroupMember{}}}, nil
}
func (d *clientDataplane) ClientGroupNow(_ context.Context, group string) (string, error) {
	if group != "节点选择" {
		return "", clientprofile.ErrNotFound
	}
	return "", nil
}
func (d *clientDataplane) SelectProxy(context.Context, string, string) error { return nil }
func (d *clientDataplane) GroupDelay(context.Context, string, string, time.Duration) (map[string]int, error) {
	return map[string]int{"a": 1}, nil
}
func (d *clientDataplane) ProxyDelay(context.Context, string, string, time.Duration) (int, error) {
	return 7, nil
}
func (d *clientDataplane) Connections(context.Context) (clientprofile.ConnectionsSnapshot, error) {
	return clientprofile.ConnectionsSnapshot{Items: []clientprofile.Connection{}}, nil
}
func (d *clientDataplane) CloseConnection(context.Context, string) error { return nil }
func (d *clientDataplane) CloseConnections(context.Context) error        { return nil }
func (d *clientDataplane) CloseConnectionsVia(context.Context, string, string) (int, error) {
	return 0, nil
}
func (d *clientDataplane) DNSQuery(context.Context, string) ([]string, error) {
	return []string{"192.0.2.1"}, nil
}
func (d *clientDataplane) ControllerPing(context.Context) (string, error) { return "test", nil }
func (d *clientDataplane) OpenConnectionLog(context.Context) (clientprofile.ConnectionLogReader, error) {
	return nil, errors.New("no log stream")
}
func (d *clientDataplane) ClientRules(context.Context) ([]clientprofile.Rule, error) {
	return []clientprofile.Rule{
		{Type: "DomainSuffix", Payload: "bilibili.com", Proxy: "DIRECT", Source: "profile"},
		{Type: "DomainSuffix", Payload: "hdslb.com", Proxy: "DIRECT", Source: "profile"},
		{Type: "RuleSet", Payload: "proxy", Proxy: "节点选择", Source: "profile"},
	}, nil
}
func (d *clientDataplane) RuleProviders(context.Context) ([]clientprofile.RuleProvider, error) {
	return []clientprofile.RuleProvider{{Name: "proxy", Behavior: "Domain", RuleCount: 1200, VehicleType: "HTTP"}}, nil
}
func (d *clientDataplane) RefreshRuleProvider(_ context.Context, name string) error {
	if name != "proxy" {
		return clientprofile.ErrNotFound
	}
	return nil
}

func newClientTestServer(t *testing.T) (*Server, *clientDataplane) {
	t.Helper()
	database, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "client.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	box, err := secret.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	dataplane := &clientDataplane{}
	service, err := clientprofile.NewService(database, box, clientprofile.WithDataplane(dataplane))
	if err != nil {
		t.Fatal(err)
	}
	server, err := NewServer(&stubBundleService{}, slog.New(slog.NewTextHandler(io.Discard, nil)), WithClient(service, testClientToken))
	if err != nil {
		t.Fatal(err)
	}
	return server, dataplane
}

func clientRequest(t *testing.T, handler http.Handler, method, path, body string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.RemoteAddr = "127.0.0.1:40000"
	request.Header.Set("Authorization", "Bearer "+testClientToken)
	for key, value := range headers {
		if value == "" {
			request.Header.Del(key)
		} else {
			request.Header.Set(key, value)
		}
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

func clientErrorCode(t *testing.T, recorder *httptest.ResponseRecorder) string {
	t.Helper()
	var payload struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode error body %q: %v", recorder.Body.String(), err)
	}
	return payload.Error.Code
}

func TestClientAPIAuth(t *testing.T) {
	server, _ := newClientTestServer(t)
	handler := server.Handler()
	if got := clientRequest(t, handler, http.MethodGet, "/api/v1/client/status", "", map[string]string{"Authorization": ""}); got.Code != http.StatusUnauthorized {
		t.Fatalf("no token: %d", got.Code)
	}
	if got := clientRequest(t, handler, http.MethodGet, "/api/v1/client/status", "", map[string]string{"Authorization": "Bearer wrong"}); got.Code != http.StatusUnauthorized || clientErrorCode(t, got) != "unauthenticated" {
		t.Fatalf("wrong token: %d", got.Code)
	}
	request := httptest.NewRequest(http.MethodGet, "/api/v1/client/status", nil)
	request.RemoteAddr = "192.0.2.10:5000"
	request.Header.Set("Authorization", "Bearer "+testClientToken)
	remote := httptest.NewRecorder()
	handler.ServeHTTP(remote, request)
	if remote.Code != http.StatusForbidden {
		t.Fatalf("non-loopback caller: %d", remote.Code)
	}
	ok := clientRequest(t, handler, http.MethodGet, "/api/v1/client/status", "", nil)
	if ok.Code != http.StatusOK || ok.Header().Get("X-HX-Revision") != "0" {
		t.Fatalf("status: %d revision=%q body=%s", ok.Code, ok.Header().Get("X-HX-Revision"), ok.Body)
	}
	var status clientprofile.Status
	if err := json.Unmarshal(ok.Body.Bytes(), &status); err != nil {
		t.Fatal(err)
	}
	if status.Mode != clientprofile.ModeRule || status.TUN.Available || status.TUN.Reason != "foreign_tun" || len(status.ForeignTUN) != 1 {
		t.Fatalf("status = %+v", status)
	}
	// Meta is Verge's default TUN; no detector is wired here, so no unit or process.
	if fp := status.ForeignProxy; fp.Service != nil || fp.Processes == nil || len(fp.Processes) != 0 || len(fp.TUN) != 1 || fp.TUN[0] != "Meta" {
		t.Fatalf("status = %+v", status)
	}
}

func TestClientAPINotRegisteredInServerProfile(t *testing.T) {
	server, err := NewServer(&stubBundleService{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	recorder := clientRequest(t, server.Handler(), http.MethodGet, "/api/v1/client/status", "", nil)
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("server profile answered %d", recorder.Code)
	}
}

func TestClientAPIRevisionConflict(t *testing.T) {
	server, _ := newClientTestServer(t)
	handler := server.Handler()
	stale := clientRequest(t, handler, http.MethodPut, "/api/v1/client/mode", `{"mode":"global"}`, map[string]string{"If-Match": "999"})
	if stale.Code != http.StatusConflict || clientErrorCode(t, stale) != "revision_conflict" {
		t.Fatalf("stale If-Match: %d %s", stale.Code, stale.Body)
	}
	fresh := clientRequest(t, handler, http.MethodPut, "/api/v1/client/mode", `{"mode":"global"}`, map[string]string{"If-Match": "0"})
	if fresh.Code != http.StatusOK || fresh.Header().Get("X-HX-Revision") != "1" {
		t.Fatalf("fresh If-Match: %d revision=%s %s", fresh.Code, fresh.Header().Get("X-HX-Revision"), fresh.Body)
	}
	if !strings.Contains(fresh.Body.String(), `"mode":"global"`) {
		t.Fatalf("PUT /mode did not answer the new status: %s", fresh.Body)
	}
	if tun := clientRequest(t, handler, http.MethodPut, "/api/v1/client/tun", `{"enabled":true}`, nil); tun.Code != http.StatusConflict || clientErrorCode(t, tun) != "tun_unavailable" {
		t.Fatalf("tun with a foreign TUN: %d %s", tun.Code, tun.Body)
	}
	if bad := clientRequest(t, handler, http.MethodPut, "/api/v1/client/mode", `{"mode":"fast"}`, nil); bad.Code != http.StatusBadRequest {
		t.Fatalf("invalid mode: %d", bad.Code)
	}
}

func TestClientAPIProfilesAndEnhancements(t *testing.T) {
	server, dataplane := newClientTestServer(t)
	handler := server.Handler()
	created := clientRequest(t, handler, http.MethodPost, "/api/v1/client/profiles",
		`{"name":"本地","type":"local","content":"rules:\n  - MATCH,DIRECT\n"}`, nil)
	if created.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", created.Code, created.Body)
	}
	var view clientprofile.ProfileView
	_ = json.Unmarshal(created.Body.Bytes(), &view)
	if activated := clientRequest(t, handler, http.MethodPut, "/api/v1/client/profiles/active", `{"id":"`+view.ID+`"}`, nil); activated.Code != http.StatusOK {
		t.Fatalf("activate: %d %s", activated.Code, activated.Body)
	}
	if deleted := clientRequest(t, handler, http.MethodDelete, "/api/v1/client/profiles/"+view.ID, "", nil); deleted.Code != http.StatusConflict || clientErrorCode(t, deleted) != "profile_active" {
		t.Fatalf("delete active: %d %s", deleted.Code, deleted.Body)
	}
	path := "/api/v1/client/enhancements/" + view.ID + "/rules"
	if saved := clientRequest(t, handler, http.MethodPut, path, "prepend:\n  - DOMAIN,a.example,DIRECT\n", nil); saved.Code != http.StatusNoContent {
		t.Fatalf("save layer: %d %s", saved.Code, saved.Body)
	}
	if broken := clientRequest(t, handler, http.MethodPut, path, "prepend: [unclosed\n", nil); broken.Code != http.StatusUnprocessableEntity || clientErrorCode(t, broken) != "compile_failed" {
		t.Fatalf("broken layer: %d %s", broken.Code, broken.Body)
	}
	dataplane.validateErr = clientprofile.NameConflict(io.ErrUnexpectedEOF)
	if conflict := clientRequest(t, handler, http.MethodPut, path, "prepend: []\n", nil); conflict.Code != http.StatusUnprocessableEntity || clientErrorCode(t, conflict) != "name_conflict" {
		t.Fatalf("name conflict: %d %s", conflict.Code, conflict.Body)
	}
	dataplane.validateErr = nil
	kept := clientRequest(t, handler, http.MethodGet, path, "", nil)
	if kept.Code != http.StatusOK || !strings.Contains(kept.Body.String(), "a.example") {
		t.Fatalf("a refused layer replaced the saved one: %s", kept.Body)
	}
	content := clientRequest(t, handler, http.MethodGet, "/api/v1/client/profiles/"+view.ID+"/content", "", nil)
	if content.Code != http.StatusOK || !strings.Contains(content.Body.String(), "MATCH,DIRECT") {
		t.Fatalf("content: %d %s", content.Code, content.Body)
	}
	if missing := clientRequest(t, handler, http.MethodGet, "/api/v1/client/profiles/p_missing/content", "", nil); missing.Code != http.StatusNotFound {
		t.Fatalf("missing profile: %d", missing.Code)
	}
}

func TestClientEventsStartWithState(t *testing.T) {
	server, _ := newClientTestServer(t)
	testServer := httptest.NewServer(server.Handler())
	defer testServer.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	request, _ := http.NewRequestWithContext(ctx, http.MethodGet, testServer.URL+"/api/v1/client/events?topics=state", nil)
	request.Header.Set("Authorization", "Bearer "+testClientToken)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK || !strings.HasPrefix(response.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("events: %d %s", response.StatusCode, response.Header.Get("Content-Type"))
	}
	reader := bufio.NewReader(response.Body)
	first := readEvent(t, reader)
	if first.name != "state" || first.status.Revision != 0 {
		t.Fatalf("first event = %+v", first)
	}
	change := clientRequest(t, server.Handler(), http.MethodPut, "/api/v1/client/mode", `{"mode":"direct"}`, nil)
	if change.Code != http.StatusOK {
		t.Fatalf("mode: %d", change.Code)
	}
	next := readEvent(t, reader)
	if next.name != "state" || next.status.Revision != 1 || next.status.Mode != clientprofile.ModeDirect {
		t.Fatalf("event after change = %+v", next)
	}
	cancel()
}

type sseEvent struct {
	name   string
	status clientprofile.Status
}

func readEvent(t *testing.T, reader *bufio.Reader) sseEvent {
	t.Helper()
	var event sseEvent
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("read event: %v", err)
		}
		line = strings.TrimRight(line, "\n")
		switch {
		case strings.HasPrefix(line, "event: "):
			event.name = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &event.status); err != nil {
				t.Fatalf("decode %s: %v", line, err)
			}
		case line == "" && event.name != "":
			return event
		}
	}
}

func TestIfMatchParsing(t *testing.T) {
	for raw, want := range map[string]string{`42`: "42", `"42"`: "42", `W/"7"`: "7"} {
		request := httptest.NewRequest(http.MethodPut, "/", nil)
		request.Header.Set("If-Match", raw)
		value, err := ifMatch(request)
		if err != nil || value == nil || strconv.FormatUint(*value, 10) != want {
			t.Errorf("If-Match %s = %v, %v", raw, value, err)
		}
	}
}

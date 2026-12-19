package api

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HengXin666/hx-pxy/internal/auth"
	"github.com/HengXin666/hx-pxy/internal/clientprofile"
	"github.com/HengXin666/hx-pxy/internal/secret"
	"github.com/HengXin666/hx-pxy/internal/store"
	"github.com/HengXin666/hx-pxy/internal/systemsettings"
)

// newUnifiedTestServer is a server-profile daemon with the client layer and
// a configured administrator: the desktop daemon of docs/CLIENT_UNIFY.md.
func newUnifiedTestServer(t *testing.T, guard bool) (*Server, http.Handler) {
	t.Helper()
	root := t.TempDir()
	database, err := store.Open(context.Background(), filepath.Join(root, "unify.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	box, err := secret.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	tokenPath := filepath.Join(root, "admin-setup-token")
	authService, err := auth.NewService(database, tokenPath, logger, box)
	if err != nil {
		t.Fatal(err)
	}
	if err := authService.EnsureSetupToken(context.Background()); err != nil {
		t.Fatal(err)
	}
	setupToken, err := os.ReadFile(tokenPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := authService.Setup(context.Background(), strings.TrimSpace(string(setupToken)), "admin", "correct horse battery"); err != nil {
		t.Fatal(err)
	}
	client, err := clientprofile.NewService(database, box, clientprofile.WithDataplane(&clientDataplane{}))
	if err != nil {
		t.Fatal(err)
	}
	settings := systemsettings.Default()
	settings.Guard.DenyAPIGroupCreate = &guard
	server, err := NewServer(&stubBundleService{}, logger,
		WithAuth(authService),
		WithClient(client, testClientToken),
		WithSettings(&fakeSettingsService{settings: settings}),
		WithSystemInfo(SystemInfo{Application: "HX-Pxy", Version: "test", Profile: "server", ClientTokenFile: "/data/client-token"}),
	)
	if err != nil {
		t.Fatal(err)
	}
	return server, server.Handler()
}

func localRequest(t *testing.T, handler http.Handler, method, path, body, token string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.RemoteAddr = "127.0.0.1:41000"
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

func TestLocalTokenIsAdministratorFromLoopbackOnly(t *testing.T) {
	_, handler := newUnifiedTestServer(t, false)
	// The administrator exists, so no credential means 401.
	if got := localRequest(t, handler, http.MethodGet, "/api/v1/settings", "", "", nil); got.Code != http.StatusUnauthorized {
		t.Fatalf("no credential: %d %s", got.Code, got.Body)
	}
	if got := localRequest(t, handler, http.MethodGet, "/api/v1/settings", "", testClientToken, nil); got.Code != http.StatusOK {
		t.Fatalf("local token on a server route: %d %s", got.Code, got.Body)
	}
	// Writes need no CSRF token with the local token.
	body := `{"guard":{"deny_api_group_create":false}}`
	if got := localRequest(t, handler, http.MethodPut, "/api/v1/settings", body, testClientToken, nil); got.Code >= 300 {
		t.Fatalf("local token write: %d %s", got.Code, got.Body)
	}
	wrong := strings.Repeat("f", 64)
	if got := localRequest(t, handler, http.MethodGet, "/api/v1/settings", "", wrong, nil); got.Code != http.StatusUnauthorized {
		t.Fatalf("wrong token: %d", got.Code)
	}
	for _, header := range []string{"X-Forwarded-For", "X-Real-IP", "Forwarded"} {
		got := localRequest(t, handler, http.MethodGet, "/api/v1/settings", "", testClientToken, map[string]string{header: "203.0.113.9"})
		if got.Code != http.StatusUnauthorized {
			t.Fatalf("relayed request (%s) must not count as local: %d", header, got.Code)
		}
	}
	remote := httptest.NewRequest(http.MethodGet, "/api/v1/settings", nil)
	remote.RemoteAddr = "192.0.2.7:5000"
	remote.Header.Set("Authorization", "Bearer "+testClientToken)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, remote)
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("non-loopback caller with the token: %d", recorder.Code)
	}
}

func TestLocalTokenNeverOpensTerminalRoutes(t *testing.T) {
	_, handler := newUnifiedTestServer(t, false)
	for _, path := range []string{"/api/v1/terminal/status", "/api/v1/terminal/files", "/api/v1/terminal/ws"} {
		if got := localRequest(t, handler, http.MethodGet, path, "", testClientToken, nil); got.Code != http.StatusUnauthorized {
			t.Fatalf("%s with the local token: %d", path, got.Code)
		}
	}
}

func TestLocalTokenObeysGroupCreationGuard(t *testing.T) {
	_, handler := newUnifiedTestServer(t, true)
	got := localRequest(t, handler, http.MethodPost, "/api/v1/proxy-groups", `{"name":"x"}`, testClientToken, nil)
	if got.Code != http.StatusForbidden || clientErrorCode(t, got) != "api_group_create_denied" {
		t.Fatalf("guarded create with the local token: %d %s", got.Code, got.Body)
	}
}

func TestClientRoutesRejectRelayedToken(t *testing.T) {
	_, handler := newUnifiedTestServer(t, false)
	if got := localRequest(t, handler, http.MethodGet, "/api/v1/client/status", "", testClientToken, nil); got.Code != http.StatusOK {
		t.Fatalf("client status with token: %d %s", got.Code, got.Body)
	}
	got := localRequest(t, handler, http.MethodGet, "/api/v1/client/status", "", testClientToken, map[string]string{"X-Forwarded-For": "203.0.113.9"})
	if got.Code != http.StatusUnauthorized {
		t.Fatalf("relayed client request: %d", got.Code)
	}
}

func TestSystemInfoDiscovery(t *testing.T) {
	_, handler := newUnifiedTestServer(t, false)
	got := localRequest(t, handler, http.MethodGet, "/api/v1/system/info", "", "", nil)
	if got.Code != http.StatusOK {
		t.Fatalf("local discovery without a credential: %d %s", got.Code, got.Body)
	}
	var info struct {
		Profile         string   `json:"profile"`
		Features        []string `json:"features"`
		Revision        uint64   `json:"revision"`
		ClientTokenFile string   `json:"client_token_file"`
	}
	if err := json.Unmarshal(got.Body.Bytes(), &info); err != nil {
		t.Fatal(err)
	}
	if info.Profile != "server" || info.ClientTokenFile != "/data/client-token" || info.Revision == 0 {
		t.Fatalf("info = %+v", info)
	}
	if !containsString(info.Features, "client") || !containsString(info.Features, "settings") || !containsString(info.Features, "events") {
		t.Fatalf("features = %v", info.Features)
	}
	relayed := localRequest(t, handler, http.MethodGet, "/api/v1/system/info", "", "", map[string]string{"X-Forwarded-For": "203.0.113.9"})
	if relayed.Code != http.StatusUnauthorized {
		t.Fatalf("relayed discovery must authenticate: %d", relayed.Code)
	}
}

func TestSystemInfoHidesTokenPathWithoutClientLayer(t *testing.T) {
	server, err := NewServer(&stubBundleService{}, slog.New(slog.NewTextHandler(io.Discard, nil)),
		WithSystemInfo(SystemInfo{Application: "HX-Pxy", Version: "test", ClientTokenFile: "/data/client-token"}))
	if err != nil {
		t.Fatal(err)
	}
	got := localRequest(t, server.Handler(), http.MethodGet, "/api/v1/system/info", "", "", nil)
	if strings.Contains(got.Body.String(), "client_token_file") || !strings.Contains(got.Body.String(), `"profile":"server"`) {
		t.Fatalf("body = %s", got.Body)
	}
	if strings.Contains(got.Body.String(), `"client"`) {
		t.Fatalf("no client feature without the layer: %s", got.Body)
	}
}

func TestChangeOf(t *testing.T) {
	cases := map[string][3]string{
		"/api/v1/listeners":                   {"listeners", "", "y"},
		"/api/v1/listeners/abc":               {"listeners", "abc", "y"},
		"/api/v1/proxy-groups/g1/select":      {"proxy-groups", "g1", "y"},
		"/api/v1/residential/channels/c1":     {"residential/channels", "c1", "y"},
		"/api/v1/client/profiles/p1/activate": {"client/profiles", "p1", "y"},
		"/api/v1/auth/login":                  {"", "", "n"},
		"/api/v1/terminal/exec":               {"", "", "n"},
		"/health/live":                        {"", "", "n"},
	}
	for path, want := range cases {
		kind, id, ok := changeOf(path)
		if kind != want[0] || id != want[1] || ok != (want[2] == "y") {
			t.Errorf("changeOf(%q) = %q %q %v, want %v", path, kind, id, ok, want)
		}
	}
}

func TestRevisionBumpsOnlyOnSuccessfulWrites(t *testing.T) {
	server, handler := newUnifiedTestServer(t, false)
	before := server.events.current()
	localRequest(t, handler, http.MethodGet, "/api/v1/settings", "", testClientToken, nil)
	if server.events.current() != before {
		t.Fatal("a read must not bump the revision")
	}
	if got := localRequest(t, handler, http.MethodPut, "/api/v1/settings", `{"guard":{}}`, testClientToken, nil); got.Code >= 300 {
		t.Fatalf("write: %d %s", got.Code, got.Body)
	}
	if server.events.current() != before+1 {
		t.Fatalf("revision %d after one write from %d", server.events.current(), before)
	}
	// A rejected write (bad JSON) changes nothing.
	if got := localRequest(t, handler, http.MethodPut, "/api/v1/settings", `{`, testClientToken, nil); got.Code < 400 {
		t.Fatalf("bad write: %d", got.Code)
	}
	// An unauthenticated write never reaches the handler.
	localRequest(t, handler, http.MethodPut, "/api/v1/settings", `{"guard":{}}`, "", nil)
	if server.events.current() != before+1 {
		t.Fatalf("failed writes bumped the revision to %d", server.events.current())
	}
}

func TestEventsStreamDeliversChanges(t *testing.T) {
	_, handler := newUnifiedTestServer(t, false)
	testServer := httptest.NewServer(handler)
	t.Cleanup(testServer.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	request, _ := http.NewRequestWithContext(ctx, http.MethodGet, testServer.URL+EventsPath, nil)
	request.Header.Set("Authorization", "Bearer "+testClientToken)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("events: %d", response.StatusCode)
	}
	reader := bufio.NewReader(response.Body)
	first := readStateEvent(t, reader)
	if first.Kind != "*" || first.Revision == 0 {
		t.Fatalf("first event = %+v", first)
	}
	write, _ := http.NewRequest(http.MethodPut, testServer.URL+"/api/v1/settings", strings.NewReader(`{"guard":{}}`))
	write.Header.Set("Authorization", "Bearer "+testClientToken)
	write.Header.Set("Content-Type", "application/json")
	writeResponse, err := http.DefaultClient.Do(write)
	if err != nil {
		t.Fatal(err)
	}
	writeResponse.Body.Close()
	next := readStateEvent(t, reader)
	if next.Kind != "settings" || next.Revision != first.Revision+1 {
		t.Fatalf("change event = %+v after %+v", next, first)
	}
}

func readStateEvent(t *testing.T, reader *bufio.Reader) ChangeEvent {
	t.Helper()
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("read event: %v", err)
		}
		if data, ok := strings.CutPrefix(strings.TrimSpace(line), "data: "); ok {
			var event ChangeEvent
			if err := json.Unmarshal([]byte(data), &event); err != nil {
				t.Fatal(err)
			}
			return event
		}
	}
}

func TestEventHubBoundsSlowReaders(t *testing.T) {
	hub := newEventHub(time.UnixMilli(1000))
	stream, closeStream, err := hub.subscribe()
	if err != nil {
		t.Fatal(err)
	}
	defer closeStream()
	for range eventStreamBuffer + 10 {
		hub.publish("nodes", "")
	}
	if len(stream.events) != eventStreamBuffer || !stream.overflow.Load() {
		t.Fatalf("buffer %d overflow %v", len(stream.events), stream.overflow.Load())
	}
	if hub.current() != 1000+eventStreamBuffer+10 {
		t.Fatalf("revision = %d", hub.current())
	}
	for range maxEventStreams - 1 {
		if _, _, err := hub.subscribe(); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := hub.subscribe(); err == nil {
		t.Fatal("streams must be bounded")
	}
}

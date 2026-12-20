package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/HengXin666/hx-pxy/internal/remote"
	"github.com/HengXin666/hx-pxy/internal/secret"
	"github.com/HengXin666/hx-pxy/internal/store"
)

const remoteTestKey = "hxk_passthroughpassthrough"

// remoteDouble is a remote hx-pxyd: key on every route but system/info, a
// node list that POST appends to, and an SSE stream that holds its second
// event until the test has read the first.
type remoteDouble struct {
	mu        sync.Mutex
	nodes     []string
	seen      []http.Header
	release   chan struct{}
	lastPaths []string
}

func (d *remoteDouble) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	d.mu.Lock()
	d.seen = append(d.seen, request.Header.Clone())
	d.lastPaths = append(d.lastPaths, request.URL.RequestURI())
	d.mu.Unlock()
	if request.URL.Path == "/api/v1/system/info" {
		writeJSON(writer, http.StatusOK, map[string]any{"version": "1.9.0", "profile": "server", "features": []string{"nodes"}})
		return
	}
	if request.Header.Get("Authorization") != "Bearer "+remoteTestKey {
		writer.Header().Set("Set-Cookie", "hx_session=remote")
		writeJSON(writer, http.StatusUnauthorized, map[string]any{"error": map[string]string{"code": "unauthenticated"}})
		return
	}
	switch request.URL.Path {
	case "/api/v1/backups":
		writeJSON(writer, http.StatusOK, map[string]any{"items": []any{}})
	case "/api/v1/nodes":
		d.mu.Lock()
		defer d.mu.Unlock()
		if request.Method == http.MethodPost {
			body, _ := io.ReadAll(request.Body)
			d.nodes = append(d.nodes, string(body))
			writer.Header().Set("Set-Cookie", "hx_session=remote")
			writeJSON(writer, http.StatusCreated, map[string]any{"created": string(body)})
			return
		}
		writeJSON(writer, http.StatusOK, map[string]any{"items": d.nodes, "query": request.URL.RawQuery})
	case "/api/v1/events":
		writer.Header().Set("Content-Type", "text/event-stream")
		writer.WriteHeader(http.StatusOK)
		fmt.Fprint(writer, "event: state\ndata: {\"revision\":1}\n\n")
		writer.(http.Flusher).Flush()
		select {
		case <-d.release:
		case <-request.Context().Done():
			return
		}
		fmt.Fprint(writer, "event: state\ndata: {\"revision\":2}\n\n")
		writer.(http.Flusher).Flush()
	default:
		http.NotFound(writer, request)
	}
}

type remoteHarness struct {
	local  *httptest.Server
	logs   *bytes.Buffer
	double *remoteDouble
	id     string
}

func newRemoteHarness(t *testing.T) remoteHarness {
	t.Helper()
	double := &remoteDouble{release: make(chan struct{})}
	h := newRemoteHarnessFor(t, double, 0)
	h.double = double
	return h
}

// newRemoteHarnessFor registers upstream as remote "tokyo" of a local daemon
// whose server cuts ordinary requests after readTimeout (0: never).
func newRemoteHarnessFor(t *testing.T, upstreamHandler http.Handler, readTimeout time.Duration) remoteHarness {
	t.Helper()
	database, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "hx.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	box, err := secret.New(bytes.Repeat([]byte{3}, 32))
	if err != nil {
		t.Fatal(err)
	}
	logs := &bytes.Buffer{}
	logger := slog.New(slog.NewTextHandler(&lockedWriter{writer: logs}, nil))
	service, err := remote.NewService(database, box, logger)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(service.Close)
	server, err := NewServer(&stubBundleService{}, logger, WithRemotes(service))
	if err != nil {
		t.Fatal(err)
	}
	local := httptest.NewUnstartedServer(server.Handler())
	local.Config.ReadTimeout = readTimeout
	local.Start()
	t.Cleanup(local.Close)
	upstream := httptest.NewServer(upstreamHandler)
	t.Cleanup(upstream.Close)

	created := doJSON(t, http.MethodPost, local.URL+RemotesPath,
		fmt.Sprintf(`{"name":"tokyo","transport":"https","url":%q,"api_key":%q}`, upstream.URL, remoteTestKey), http.StatusCreated)
	return remoteHarness{local: local, logs: logs, id: created["id"].(string)}
}

type lockedWriter struct {
	mu     sync.Mutex
	writer io.Writer
}

func (w *lockedWriter) Write(data []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.writer.Write(data)
}

func doJSON(t *testing.T, method, url, body string, want int) map[string]any {
	t.Helper()
	request, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Cookie", "hx_session=local")
	request.Header.Set("X-CSRF-Token", "local-csrf")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	raw, _ := io.ReadAll(response.Body)
	if response.StatusCode != want {
		t.Fatalf("%s %s = %d %s, want %d", method, url, response.StatusCode, raw, want)
	}
	if strings.Contains(string(raw), remoteTestKey) {
		t.Fatalf("%s %s returned the api key: %s", method, url, raw)
	}
	if response.Header.Get("Set-Cookie") != "" {
		t.Fatalf("%s %s set a cookie from the remote", method, url)
	}
	decoded := map[string]any{}
	_ = json.Unmarshal(raw, &decoded)
	return decoded
}

func TestRemoteRegistryMasksKeyAndTests(t *testing.T) {
	h := newRemoteHarness(t)
	listed := doJSON(t, http.MethodGet, h.local.URL+RemotesPath, "", http.StatusOK)
	item := listed["items"].([]any)[0].(map[string]any)
	if item["api_key_masked"] != "hxk_****ough" || item["api_key"] != nil {
		t.Fatalf("listed remote = %v", item)
	}
	result := doJSON(t, http.MethodPost, h.local.URL+RemotesPrefix+h.id+"/test", "", http.StatusOK)
	if result["ok"] != true || result["version"] != "1.9.0" {
		t.Fatalf("test = %v", result)
	}
	doJSON(t, http.MethodPut, h.local.URL+RemotesPrefix+h.id,
		`{"name":"tokyo","transport":"https","url":"http://127.0.0.1:1","api_key":"hxk_wrongwrongwrong"}`, http.StatusOK)
	unreachable := doJSON(t, http.MethodPost, h.local.URL+RemotesPrefix+h.id+"/test", "", http.StatusOK)
	if unreachable["ok"] != false || unreachable["code"] != "unreachable" {
		t.Fatalf("unreachable test = %v", unreachable)
	}
	doJSON(t, http.MethodPost, h.local.URL+RemotesPath, `{"name":"x","transport":"https","url":"http://example.com"}`, http.StatusUnprocessableEntity)
	doJSON(t, http.MethodPost, h.local.URL+RemotesPrefix+"remote-missing/test", "", http.StatusNotFound)
}

func TestRemoteUnauthorizedKey(t *testing.T) {
	h := newRemoteHarness(t)
	upstreamURL := doJSON(t, http.MethodGet, h.local.URL+RemotesPrefix+h.id, "", http.StatusOK)["url"].(string)
	doJSON(t, http.MethodPut, h.local.URL+RemotesPrefix+h.id,
		fmt.Sprintf(`{"name":"tokyo","transport":"https","url":%q,"api_key":"hxk_wrongwrongwrong"}`, upstreamURL), http.StatusOK)
	result := doJSON(t, http.MethodPost, h.local.URL+RemotesPrefix+h.id+"/test", "", http.StatusOK)
	if result["ok"] != false || result["code"] != "unauthorized" {
		t.Fatalf("test = %v", result)
	}
	// A refused key is a 502 here, never a 401 a client would read as its own.
	refused := doJSON(t, http.MethodGet, h.local.URL+RemotesPrefix+h.id+"/api/nodes", "", http.StatusBadGateway)
	if refused["error"].(map[string]any)["code"] != "remote_unauthorized" {
		t.Fatalf("passthrough with a refused key = %v", refused)
	}
}

func TestRemotePassthroughForwardsWithRemoteKeyOnly(t *testing.T) {
	h := newRemoteHarness(t)
	base := h.local.URL + RemotesPrefix + h.id + "/api/"
	created := doJSON(t, http.MethodPost, base+"nodes", `{"uri":"vless://x"}`, http.StatusCreated)
	if created["created"] != `{"uri":"vless://x"}` {
		t.Fatalf("POST through = %v", created)
	}
	listed := doJSON(t, http.MethodGet, base+"nodes?limit=5&q=a%2Fb", "", http.StatusOK)
	if listed["query"] != "limit=5&q=a%2Fb" || len(listed["items"].([]any)) != 1 {
		t.Fatalf("GET through = %v", listed)
	}
	h.double.mu.Lock()
	for _, header := range h.double.seen {
		if header.Get("Cookie") != "" || header.Get("X-CSRF-Token") != "" || header.Get("X-Forwarded-For") != "" {
			t.Errorf("local credential or forwarding header reached the remote: %v", header)
		}
	}
	h.double.mu.Unlock()

	doJSON(t, http.MethodPost, base+"auth/api-keys", `{"name":"x"}`, http.StatusForbidden)
	// ServeMux cleans a literal ".." before routing; an encoded one is refused here.
	doJSON(t, http.MethodGet, base+"../system/info", "", http.StatusNotFound)
	doJSON(t, http.MethodGet, base+"nodes/%2e%2e/x", "", http.StatusBadRequest)
	tooLarge := strings.Repeat("a", remoteBodyLimit+1)
	doJSON(t, http.MethodPost, base+"nodes", tooLarge, http.StatusRequestEntityTooLarge)

	// The passthrough write leaves the local revision alone.
	revision := func() string {
		response, err := http.Get(h.local.URL + RemotesPath)
		if err != nil {
			t.Fatal(err)
		}
		_ = response.Body.Close()
		return response.Header.Get("X-HX-State-Revision")
	}
	before := revision()
	doJSON(t, http.MethodPost, base+"nodes", `{}`, http.StatusCreated)
	if after := revision(); after != before {
		t.Fatalf("passthrough write bumped the local revision %s -> %s", before, after)
	}
	if strings.Contains(h.logs.String(), remoteTestKey) {
		t.Fatal("api key reached the log")
	}
}

func TestRemotePassthroughStreamsSSE(t *testing.T) {
	h := newRemoteHarness(t)
	request, _ := http.NewRequest(http.MethodGet, h.local.URL+RemotesPrefix+h.id+"/api/events", nil)
	request.Header.Set("Accept", "text/event-stream")
	request.Header.Set("Accept-Encoding", "gzip")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.Header.Get("Content-Type") != "text/event-stream" || response.Header.Get("Content-Encoding") != "" {
		t.Fatalf("headers = %v", response.Header)
	}
	reader := bufio.NewReader(response.Body)
	readEvent := func() string {
		done := make(chan string, 1)
		go func() {
			var event strings.Builder
			for {
				line, err := reader.ReadString('\n')
				event.WriteString(line)
				if err != nil || line == "\n" {
					done <- event.String()
					return
				}
			}
		}()
		select {
		case event := <-done:
			return event
		case <-time.After(5 * time.Second):
			t.Fatal("event not flushed through the passthrough")
			return ""
		}
	}
	// The first event arrives while the remote still holds the stream open.
	if first := readEvent(); !strings.Contains(first, `"revision":1`) {
		t.Fatalf("first event = %q", first)
	}
	close(h.double.release)
	if second := readEvent(); !strings.Contains(second, `"revision":2`) {
		t.Fatalf("second event = %q", second)
	}
}

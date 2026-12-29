package api

import (
	"bufio"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestClientProxyDelaysStreamsOneLinePerNodeThenDone(t *testing.T) {
	server, _ := newClientTestServer(t)
	recorder := clientRequest(t, server.Handler(), http.MethodPost, "/api/v1/client/proxies/delay",
		`{"names":["a","b","a","c"],"timeoutMs":3000}`, map[string]string{"Content-Type": "application/json"})
	if recorder.Code != http.StatusOK {
		t.Fatalf("status %d: %s", recorder.Code, recorder.Body.String())
	}
	if got := recorder.Header().Get("Content-Type"); got != "application/x-ndjson" {
		t.Fatalf("content type %q", got)
	}
	var lines []map[string]any
	scanner := bufio.NewScanner(strings.NewReader(recorder.Body.String()))
	for scanner.Scan() {
		var line map[string]any
		if err := json.Unmarshal(scanner.Bytes(), &line); err != nil {
			t.Fatalf("line %q: %v", scanner.Text(), err)
		}
		lines = append(lines, line)
	}
	if len(lines) != 4 {
		t.Fatalf("lines = %v, want 3 results and done", lines)
	}
	seen := map[string]bool{}
	for _, line := range lines[:3] {
		if line["delay"] != float64(7) {
			t.Fatalf("result %v", line)
		}
		seen[line["name"].(string)] = true
	}
	if !seen["a"] || !seen["b"] || !seen["c"] {
		t.Fatalf("answered %v", seen)
	}
	if lines[3]["done"] != true {
		t.Fatalf("last line %v, want done", lines[3])
	}
}

func TestClientProxyDelaysRejectsAnEmptyList(t *testing.T) {
	server, _ := newClientTestServer(t)
	recorder := clientRequest(t, server.Handler(), http.MethodPost, "/api/v1/client/proxies/delay",
		`{"names":[]}`, map[string]string{"Content-Type": "application/json"})
	if recorder.Code != http.StatusBadRequest || clientErrorCode(t, recorder) != "invalid_request" {
		t.Fatalf("status %d: %s", recorder.Code, recorder.Body.String())
	}
}

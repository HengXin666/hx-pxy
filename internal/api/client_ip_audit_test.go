package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
	"github.com/HengXin666/hx-pxy/internal/secret"
	"github.com/HengXin666/hx-pxy/internal/store"
)

func newIPAuditTestServer(t *testing.T) http.Handler {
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
	service, err := clientprofile.NewService(database, box,
		clientprofile.WithDataplane(&clientDataplane{}), clientprofile.WithIPAuditStore(database))
	if err != nil {
		t.Fatal(err)
	}
	server, err := NewServer(&stubBundleService{}, slog.New(slog.NewTextHandler(io.Discard, nil)), WithClient(service, testClientToken))
	if err != nil {
		t.Fatal(err)
	}
	return server.Handler()
}

func TestClientIPAuditAPI(t *testing.T) {
	handler := newIPAuditTestServer(t)
	const prefix = "/api/v1/client/ip-audit"
	if got := clientRequest(t, handler, http.MethodGet, prefix+"?tag=ai-clean", "", nil); got.Code != http.StatusOK || strings.TrimSpace(got.Body.String()) != "[]" {
		t.Fatalf("list = %d %s", got.Code, got.Body)
	}
	if got := clientRequest(t, handler, http.MethodGet, prefix+"/report?node=none", "", nil); got.Code != http.StatusNotFound {
		t.Fatalf("missing report = %d", got.Code)
	}
	if got := clientRequest(t, handler, http.MethodGet, prefix+"/runs/current", "", nil); got.Code != http.StatusNotFound {
		t.Fatalf("no run = %d", got.Code)
	}
	if got := clientRequest(t, handler, http.MethodPost, prefix+"/runs", `{"group":"没有这个组"}`, nil); got.Code != http.StatusNotFound {
		t.Fatalf("unknown group = %d %s", got.Code, got.Body)
	}
	got := clientRequest(t, handler, http.MethodPut, prefix+"/keys", `{"abuseipdb":"secret-key"}`, nil)
	if got.Code != http.StatusOK || strings.Contains(got.Body.String(), "secret-key") {
		t.Fatalf("set keys = %d %s", got.Code, got.Body)
	}
	got = clientRequest(t, handler, http.MethodGet, prefix+"/keys", "", nil)
	var state map[string]bool
	if err := json.Unmarshal(got.Body.Bytes(), &state); err != nil || !state["abuseipdb"] || state["ipinfo"] {
		t.Fatalf("keys = %s, %v", got.Body, err)
	}
}

func TestClientIPAutoAuditAPI(t *testing.T) {
	handler := newIPAuditTestServer(t)
	const prefix = "/api/v1/client/ip-audit"
	got := clientRequest(t, handler, http.MethodGet, prefix+"/auto", "", nil)
	var status clientprofile.IPAutoStatus
	if err := json.Unmarshal(got.Body.Bytes(), &status); got.Code != http.StatusOK || err != nil || !status.Auto || status.EveryHours != 24 {
		t.Fatalf("auto = %d %s", got.Code, got.Body)
	}
	got = clientRequest(t, handler, http.MethodPut, prefix+"/auto", `{"auto":false,"everyHours":12}`, nil)
	if err := json.Unmarshal(got.Body.Bytes(), &status); got.Code != http.StatusOK || err != nil || status.Auto || status.EveryHours != 12 {
		t.Fatalf("set auto = %d %s", got.Code, got.Body)
	}
	if got = clientRequest(t, handler, http.MethodPut, prefix+"/auto", `{"everyHours":0}`, nil); got.Code != http.StatusBadRequest {
		t.Fatalf("bad cadence = %d %s", got.Code, got.Body)
	}
	if got = clientRequest(t, handler, http.MethodPost, prefix+"/auto/run", "", nil); got.Code != http.StatusAccepted {
		t.Fatalf("run now = %d %s", got.Code, got.Body)
	}
	got = clientRequest(t, handler, http.MethodGet, prefix+"/classes", "", nil)
	var classes []clientprofile.IPAuditClass
	if err := json.Unmarshal(got.Body.Bytes(), &classes); got.Code != http.StatusOK || err != nil || len(classes) != 6 || classes[2].Group != "AI 可用" || classes[3].Group != "Gemini 可用" {
		t.Fatalf("classes = %d %s", got.Code, got.Body)
	}
	if got = clientRequest(t, handler, http.MethodGet, prefix+"?class=ai", "", nil); got.Code != http.StatusOK || strings.TrimSpace(got.Body.String()) != "[]" {
		t.Fatalf("class filter = %d %s", got.Code, got.Body)
	}
}

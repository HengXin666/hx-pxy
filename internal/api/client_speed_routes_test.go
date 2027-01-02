package api

import (
	"context"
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

func TestClientSpeedAPI(t *testing.T) {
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
		clientprofile.WithDataplane(&clientDataplane{}), clientprofile.WithSpeedStore(database))
	if err != nil {
		t.Fatal(err)
	}
	server, err := NewServer(&stubBundleService{}, slog.New(slog.NewTextHandler(io.Discard, nil)), WithClient(service, testClientToken))
	if err != nil {
		t.Fatal(err)
	}
	handler := server.Handler()
	const prefix = "/api/v1/client/speed"
	for _, path := range []string{prefix + "/history", prefix + "/test"} {
		method := http.MethodGet
		if strings.HasSuffix(path, "/test") {
			method = http.MethodPost
		}
		if got := clientRequest(t, handler, method, path, "", nil); got.Code != http.StatusBadRequest {
			t.Fatalf("%s without node = %d %s", path, got.Code, got.Body)
		}
	}
	got := clientRequest(t, handler, http.MethodGet, prefix+"/history?node=JP", "", nil)
	if got.Code != http.StatusOK || !strings.Contains(got.Body.String(), `"results":[]`) {
		t.Fatalf("history = %d %s", got.Code, got.Body)
	}
	got = clientRequest(t, handler, http.MethodGet, prefix+"/sampler", "", nil)
	if got.Code != http.StatusOK || !strings.Contains(got.Body.String(), `"auto":false`) ||
		!strings.Contains(got.Body.String(), `"bytes":500000000`) || !strings.Contains(got.Body.String(), `"traffic":{`) {
		t.Fatalf("sampler = %d %s", got.Code, got.Body)
	}
	if got = clientRequest(t, handler, http.MethodPut, prefix+"/sampler", `{"monthlyMB":-1}`, nil); got.Code != http.StatusBadRequest {
		t.Fatalf("bad budget = %d %s", got.Code, got.Body)
	}
	got = clientRequest(t, handler, http.MethodPut, prefix+"/sampler", `{"metered":true,"monthlyMB":50}`, nil)
	if got.Code != http.StatusOK || !strings.Contains(got.Body.String(), `"metered":true`) || !strings.Contains(got.Body.String(), `"bytes":50000000`) {
		t.Fatalf("set sampler = %d %s", got.Code, got.Body)
	}
}

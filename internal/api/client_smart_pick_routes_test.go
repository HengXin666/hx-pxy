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

func TestClientSmartPickAPI(t *testing.T) {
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
	const prefix = "/api/v1/client/smart-pick"
	got := clientRequest(t, handler, http.MethodGet, prefix, "", nil)
	if got.Code != http.StatusOK || !strings.Contains(got.Body.String(), `"switchMargin":1.2`) || !strings.Contains(got.Body.String(), `"confirmRounds":2`) {
		t.Fatalf("view = %d %s", got.Code, got.Body)
	}
	if got = clientRequest(t, handler, http.MethodPut, prefix+"/slots/default:any", `{}`, nil); got.Code != http.StatusBadRequest {
		t.Fatalf("missing enabled = %d %s", got.Code, got.Body)
	}
	if got = clientRequest(t, handler, http.MethodPut, prefix+"/slots/nope:any", `{"enabled":true}`, nil); got.Code != http.StatusBadRequest {
		t.Fatalf("unknown purpose = %d %s", got.Code, got.Body)
	}
	got = clientRequest(t, handler, http.MethodPut, prefix+"/slots/ai:jp", `{"enabled":true}`, nil)
	if got.Code != http.StatusOK || !strings.Contains(got.Body.String(), `"id":"ai:JP"`) || !strings.Contains(got.Body.String(), `"enabled":true`) ||
		!strings.Contains(got.Body.String(), `"reason":"no_group"`) {
		t.Fatalf("enable = %d %s", got.Code, got.Body)
	}
	got = clientRequest(t, handler, http.MethodGet, prefix, "", nil)
	if got.Code != http.StatusOK || !strings.Contains(got.Body.String(), `"id":"ai:JP"`) {
		t.Fatalf("an enabled slot without its group stays listed: %d %s", got.Code, got.Body)
	}
	if got = clientRequest(t, handler, http.MethodPost, prefix+"/slots/ai:JP/unpin", "", nil); got.Code != http.StatusNotFound {
		t.Fatalf("unpin without a group = %d %s", got.Code, got.Body)
	}
}

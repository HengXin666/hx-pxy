package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/HengXin666/hx-pxy/internal/listener"
)

type stubListenerUsage struct {
	deleted [][]string
	days    []int
}

func (s *stubListenerUsage) Usage(context.Context) ([]listener.Usage, time.Time, error) {
	used := time.Date(2026, 12, 30, 8, 0, 0, 0, time.UTC)
	return []listener.Usage{
		{ListenerID: "l-a", UploadBytes: 1, Connections: 2, LastUsedAt: &used, TrackedSince: used.Add(-time.Hour)},
		{ListenerID: "l-b", TrackedSince: used},
	}, time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC), nil
}

func (s *stubListenerUsage) DeleteUnused(_ context.Context, ids []string, days int) ([]listener.Usage, error) {
	s.deleted, s.days = append(s.deleted, ids), append(s.days, days)
	for _, id := range ids {
		if id == "l-a" {
			return nil, fmt.Errorf("%w: listener %s was used", listener.ErrInvalid, id)
		}
	}
	return []listener.Usage{{ListenerID: ids[0]}}, nil
}

func newListenerUsageTestServer(t *testing.T, stub *stubListenerUsage) http.Handler {
	t.Helper()
	base, _ := newClientTestServer(t)
	server, err := NewServer(&stubBundleService{}, slog.New(slog.NewTextHandler(io.Discard, nil)),
		WithClient(base.client, testClientToken), WithListenerUsage(stub))
	if err != nil {
		t.Fatal(err)
	}
	return server.Handler()
}

func TestClientListenerUsage(t *testing.T) {
	handler := newListenerUsageTestServer(t, &stubListenerUsage{})
	got := clientRequest(t, handler, http.MethodGet, "/api/v1/client/listeners/usage", "", nil)
	var body struct {
		Since string           `json:"shared_member_tracked_since"`
		Items []map[string]any `json:"items"`
	}
	if got.Code != http.StatusOK || json.Unmarshal(got.Body.Bytes(), &body) != nil || len(body.Items) != 2 {
		t.Fatalf("usage: %d %s", got.Code, got.Body.String())
	}
	if body.Since != "2026-12-29T00:00:00Z" || body.Items[0]["last_used_at"] != "2026-12-30T08:00:00Z" || body.Items[1]["last_used_at"] != nil {
		t.Fatalf("usage body = %s", got.Body.String())
	}
	if got := clientRequest(t, handler, http.MethodGet, "/api/v1/client/listeners/usage", "", map[string]string{"Authorization": ""}); got.Code != http.StatusUnauthorized {
		t.Fatalf("usage without token: %d", got.Code)
	}
}

func TestClientDeleteUnused(t *testing.T) {
	stub := &stubListenerUsage{}
	handler := newListenerUsageTestServer(t, stub)
	for _, body := range []string{`{}`, `{"ids":["l-b"]}`, `{"idle_days":30}`} {
		if got := clientRequest(t, handler, http.MethodPost, "/api/v1/client/listeners/unused/delete", body, nil); got.Code != http.StatusBadRequest {
			t.Fatalf("%s: %d, want 400 (nothing is deleted by default)", body, got.Code)
		}
	}
	if len(stub.deleted) != 0 {
		t.Fatal("a refused request reached the service")
	}
	if got := clientRequest(t, handler, http.MethodPost, "/api/v1/client/listeners/unused/delete", `{"ids":["l-b","l-a"],"idle_days":30}`, nil); got.Code != http.StatusUnprocessableEntity {
		t.Fatalf("a used listener in the batch: %d %s", got.Code, got.Body.String())
	}
	if got := clientRequest(t, handler, http.MethodPost, "/api/v1/client/listeners/unused/delete", `{"ids":["l-b"],"idle_days":0}`, nil); got.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", got.Code, got.Body.String())
	}
	if len(stub.days) != 2 || stub.days[1] != 0 {
		t.Fatalf("idle days passed = %v", stub.days)
	}
}

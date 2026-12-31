package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/listener"
)

type stubRepin struct {
	plan    []listener.Repin
	repined [][]string
	deleted [][]string
}

func (s *stubRepin) RepinPlan(context.Context) ([]listener.Repin, error) { return s.plan, nil }

func (s *stubRepin) Repin(_ context.Context, ids []string) ([]listener.Repin, error) {
	s.repined = append(s.repined, ids)
	return nil, nil
}

func (s *stubRepin) DeleteWithheld(_ context.Context, ids []string) ([]listener.Repin, error) {
	s.deleted = append(s.deleted, ids)
	for _, id := range ids {
		if id == "l-live" {
			return nil, fmt.Errorf("%w: listener %s is not withheld without a replacement", listener.ErrInvalid, id)
		}
	}
	return []listener.Repin{{ListenerID: ids[0]}}, nil
}

func newRepinTestServer(t *testing.T, stub *stubRepin) http.Handler {
	t.Helper()
	base, _ := newClientTestServer(t)
	server, err := NewServer(&stubBundleService{}, slog.New(slog.NewTextHandler(io.Discard, nil)),
		WithClient(base.client, testClientToken), WithListenerRepin(stub))
	if err != nil {
		t.Fatal(err)
	}
	return server.Handler()
}

func TestClientRepinPreviewAndSelectiveApply(t *testing.T) {
	stub := &stubRepin{plan: []listener.Repin{
		{ListenerID: "l-a", ListenerName: "pq7965", OldNodeName: "US 33", OldState: "retired", Region: "US", NewNodeID: "n-us", NewNodeName: "US 004"},
		{ListenerID: "l-d", ListenerName: "harklane-04", OldNodeName: "JP 63", OldState: "retired", Region: "JP", Reason: listener.RepinNoLiveNode},
	}}
	handler := newRepinTestServer(t, stub)

	got := clientRequest(t, handler, http.MethodGet, "/api/v1/client/listeners/repin", "", nil)
	var preview struct{ Items []listener.Repin }
	if got.Code != http.StatusOK || json.Unmarshal(got.Body.Bytes(), &preview) != nil || len(preview.Items) != 2 || preview.Items[1].Reason != listener.RepinNoLiveNode {
		t.Fatalf("preview: %d %s", got.Code, got.Body.String())
	}
	if got := clientRequest(t, handler, http.MethodPost, "/api/v1/client/listeners/repin", `{"ids":["l-a"]}`, nil); got.Code != http.StatusOK {
		t.Fatalf("apply: %d %s", got.Code, got.Body.String())
	}
	if len(stub.repined) != 1 || len(stub.repined[0]) != 1 || stub.repined[0][0] != "l-a" {
		t.Fatalf("repined = %v", stub.repined)
	}
	if got := clientRequest(t, handler, http.MethodPost, "/api/v1/client/listeners/repin", `{}`, nil); got.Code != http.StatusBadRequest {
		t.Fatalf("a body without ids must not mean every listener: %d", got.Code)
	}
	if len(stub.repined) != 1 {
		t.Fatal("a refused request reaches the service")
	}
	if got := clientRequest(t, handler, http.MethodGet, "/api/v1/client/listeners/repin", "", map[string]string{"Authorization": ""}); got.Code != http.StatusUnauthorized {
		t.Fatalf("preview without token: %d", got.Code)
	}
}

func TestClientDeleteWithheld(t *testing.T) {
	stub := &stubRepin{}
	handler := newRepinTestServer(t, stub)
	got := clientRequest(t, handler, http.MethodPost, "/api/v1/client/listeners/withheld/delete", `{"ids":["l-d"]}`, nil)
	if got.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", got.Code, got.Body.String())
	}
	got = clientRequest(t, handler, http.MethodPost, "/api/v1/client/listeners/withheld/delete", `{"ids":["l-live"]}`, nil)
	if got.Code != http.StatusUnprocessableEntity || clientErrorCode(t, got) != "validation_failed" {
		t.Fatalf("deleting a working listener: %d %s", got.Code, got.Body.String())
	}
}

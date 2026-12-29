package api

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
	"github.com/HengXin666/hx-pxy/internal/clientprofile/usage"
	"github.com/HengXin666/hx-pxy/internal/listener"
)

func TestClientAPIUsageWindow(t *testing.T) {
	server, _ := newClientTestServer(t)
	handler := server.Handler()
	got := clientRequest(t, handler, http.MethodGet, "/api/v1/client/usage?window=15m", "", nil)
	if got.Code != http.StatusOK {
		t.Fatalf("usage: %d %s", got.Code, got.Body)
	}
	for _, field := range []string{`"window":"15m"`, `"stepSeconds":60`, `"consumers":[]`, `"nodes":[]`, `"name":"节点选择"`, `"health":{`} {
		if !strings.Contains(got.Body.String(), field) {
			t.Fatalf("usage lacks %s: %s", field, got.Body)
		}
	}
	bad := clientRequest(t, handler, http.MethodGet, "/api/v1/client/usage?window=7d", "", nil)
	if bad.Code != http.StatusBadRequest || clientErrorCode(t, bad) != "invalid_request" {
		t.Fatalf("window=7d: %d %s", bad.Code, bad.Body)
	}
}

type namedListeners struct {
	ListenerService
	items []listener.Listener
}

func (n namedListeners) List(context.Context) ([]listener.Listener, error) { return n.items, nil }

func TestUsageNamesListenerConsumersByService(t *testing.T) {
	server := &Server{listeners: namedListeners{items: []listener.Listener{{ID: "listener-0123456789abcdefXYZ", Name: "Claude Code 出口"}}}}
	view := clientprofile.UsageView{View: usage.View{Consumers: []usage.ConsumerView{
		{Identity: usage.Identity{Kind: usage.KindService, Inbound: "hx-in-0123456789abcdef", Label: "hx-in-0123456789abcdef"}},
		{Identity: usage.Identity{Kind: usage.KindService, Inbound: "hx-in-unknown", Label: "hx-in-unknown"}},
		{Identity: usage.Identity{Kind: usage.KindApp, Inbound: "hx-in-0123456789abcdef", Label: "firefox"}},
	}}}
	server.nameServices(context.Background(), &view)
	labels := []string{view.Consumers[0].Label, view.Consumers[1].Label, view.Consumers[2].Label}
	if labels[0] != "Claude Code 出口" || labels[1] != "hx-in-unknown" || labels[2] != "firefox" {
		t.Fatalf("labels %v", labels)
	}
}

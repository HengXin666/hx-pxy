package mihomo

import (
	"context"
	"errors"
	"net"
	"net/http"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

func TestClientGroupNowReadsOnlyThatGroup(t *testing.T) {
	t.Parallel()
	socketPath := filepath.Join(t.TempDir(), "mihomo.sock")
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		t.Fatal(err)
	}
	var everything atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("GET /proxies", func(http.ResponseWriter, *http.Request) { everything.Add(1) })
	mux.HandleFunc("GET /proxies/{name}", func(writer http.ResponseWriter, request *http.Request) {
		switch request.PathValue("name") {
		case "节点选择":
			_, _ = writer.Write([]byte(`{"name":"节点选择","type":"Selector","now":"hk01","all":["hk01","jp02"]}`))
		case "GLOBAL":
			_, _ = writer.Write([]byte(`{"name":"GLOBAL","type":"Selector","now":"DIRECT","all":["DIRECT"]}`))
		default:
			http.NotFound(writer, request)
		}
	})
	server := &http.Server{Handler: mux}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { _ = server.Close() })
	manager := &Manager{externalProcess: true, controllerSocket: socketPath, status: Status{Running: true}}
	manager.lastCompiled.ClientGroups = []string{"节点选择", "流媒体"}
	ctx := context.Background()
	for group, want := range map[string]string{"节点选择": "hk01", "GLOBAL": "DIRECT"} {
		if now, err := manager.ClientGroupNow(ctx, group); err != nil || now != want {
			t.Errorf("ClientGroupNow(%s) = %q, %v; want %q", group, now, err, want)
		}
	}
	// hk01 is a proxy, not a group of the profile; 流媒体 is in the document but not running
	for _, name := range []string{"hk01", "流媒体", "missing"} {
		if _, err := manager.ClientGroupNow(ctx, name); !errors.Is(err, clientprofile.ErrNotFound) {
			t.Errorf("ClientGroupNow(%s) err = %v, want ErrNotFound", name, err)
		}
	}
	if everything.Load() != 0 {
		t.Fatalf("read every proxy %d times", everything.Load())
	}
}

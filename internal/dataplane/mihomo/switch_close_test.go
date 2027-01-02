package mihomo

import (
	"context"
	"net"
	"net/http"
	"path/filepath"
	"sync/atomic"
	"testing"
)

// proxiesController serves GET /proxies, /proxies/{name} and its delay test
// from a fixed table of runtime proxies.
func proxiesController(t *testing.T, proxies map[string]string, delays map[string]string) (*Manager, *atomic.Int32) {
	t.Helper()
	socketPath := filepath.Join(t.TempDir(), "mihomo.sock")
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		t.Fatal(err)
	}
	var fullReads atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("GET /proxies", func(writer http.ResponseWriter, _ *http.Request) {
		fullReads.Add(1)
		body := `{"proxies":{`
		first := true
		for name, detail := range proxies {
			if !first {
				body += ","
			}
			first = false
			body += `"` + name + `":` + detail
		}
		_, _ = writer.Write([]byte(body + "}}"))
	})
	mux.HandleFunc("GET /proxies/{name}", func(writer http.ResponseWriter, request *http.Request) {
		detail, known := proxies[request.PathValue("name")]
		if !known {
			http.NotFound(writer, request)
			return
		}
		_, _ = writer.Write([]byte(detail))
	})
	mux.HandleFunc("GET /proxies/{name}/delay", func(writer http.ResponseWriter, request *http.Request) {
		if delay, known := delays[request.PathValue("name")]; known {
			_, _ = writer.Write([]byte(delay))
			return
		}
		writer.WriteHeader(http.StatusGatewayTimeout)
		_, _ = writer.Write([]byte(`{"message":"timeout"}`))
	})
	server := &http.Server{Handler: mux}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() {
		_ = server.Close()
		_ = listener.Close()
	})
	return &Manager{externalProcess: true, controllerSocket: socketPath, status: Status{Running: true}}, &fullReads
}

func TestAutoGroupNowsReadsWholeListOnlyAfterApply(t *testing.T) {
	t.Parallel()
	proxies := map[string]string{
		"auto":   `{"type":"URLTest","now":"hk"}`,
		"fb":     `{"type":"Fallback","now":"jp"}`,
		"pick":   `{"type":"Selector","now":"hk"}`,
		"hk":     `{"type":"Vless"}`,
		"GLOBAL": `{"type":"Selector","now":"DIRECT"}`,
	}
	manager, fullReads := proxiesController(t, proxies, nil)
	ctx := context.Background()
	nows, err := manager.AutoGroupNows(ctx)
	if err != nil || len(nows) != 2 || nows["auto"] != "hk" || nows["fb"] != "jp" || fullReads.Load() != 1 {
		t.Fatalf("first read %v, %v, %d full reads; want the two automatic groups from one full read", nows, err, fullReads.Load())
	}
	if nows, err = manager.AutoGroupNows(ctx); err != nil || len(nows) != 2 || fullReads.Load() != 1 {
		t.Fatalf("second read %v, %v, %d full reads; want per-group reads", nows, err, fullReads.Load())
	}
	manager.notifyApplied()
	if _, err = manager.AutoGroupNows(ctx); err != nil || fullReads.Load() != 2 {
		t.Fatalf("after an apply %v, %d full reads; want the list read again", err, fullReads.Load())
	}
	names, err := manager.ProxyNames(ctx)
	if err != nil || len(names) != len(proxies) || !names["hk"] {
		t.Fatalf("proxy names %v, %v", names, err)
	}
}

func TestSwitchControllerMemberAlive(t *testing.T) {
	t.Parallel()
	manager, _ := proxiesController(t, map[string]string{
		"works":  `{"type":"Vless","alive":true}`,
		"marked": `{"type":"Vless","alive":false}`,
		"silent": `{"type":"Vless","alive":true}`,
	}, map[string]string{"works": `{"delay":80}`, "marked": `{"delay":80}`})
	controller := manager.SwitchController()
	for name, want := range map[string]bool{"works": true, "marked": false, "silent": false, "removed": false} {
		alive, err := controller.MemberAlive(context.Background(), name)
		if err != nil || alive != want {
			t.Errorf("MemberAlive(%q) = %v, %v; want %v", name, alive, err, want)
		}
	}
}

func TestAppliedHookRunsAfterApply(t *testing.T) {
	t.Parallel()
	manager := &Manager{}
	var calls atomic.Int32
	manager.SetAppliedHook(func() { calls.Add(1) })
	manager.notifyApplied()
	if calls.Load() != 1 {
		t.Fatalf("hook ran %d times", calls.Load())
	}
}

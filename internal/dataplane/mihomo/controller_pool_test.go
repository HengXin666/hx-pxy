package mihomo

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

// countingController serves GET /version on a fresh control socket and counts
// the connections the server accepted. The Manager owns a live process, so
// the running check dials nothing and every count is a controller call.
func countingController(tb testing.TB) (*Manager, *atomic.Int32) {
	tb.Helper()
	socketPath := filepath.Join(tb.TempDir(), "mihomo.sock")
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		tb.Fatal(err)
	}
	var dials atomic.Int32
	server := &http.Server{
		Handler: http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
			_, _ = writer.Write([]byte(`{"meta":true,"version":"v1.19.29"}`))
		}),
		ConnState: func(_ net.Conn, state http.ConnState) {
			if state == http.StateNew {
				dials.Add(1)
			}
		},
	}
	go func() { _ = server.Serve(listener) }()
	tb.Cleanup(func() { _ = server.Close() })
	return &Manager{controllerSocket: socketPath, process: &process{done: make(chan error)}, status: Status{Running: true}}, &dials
}

func TestControllerCallsReuseOneConnection(t *testing.T) {
	t.Parallel()
	manager, dials := countingController(t)
	const calls = 50
	for range calls {
		if _, err := manager.controllerCall(context.Background(), http.MethodGet, "/version", nil, time.Second, nil); err != nil {
			t.Fatal(err)
		}
	}
	if !manager.controllerAnswers() {
		t.Fatal("controller probe failed")
	}
	if got := dials.Load(); got != 1 {
		t.Fatalf("%d controller calls dialed %d connections, want 1", calls+1, got)
	}
}

func BenchmarkControllerCall(b *testing.B) {
	manager, dials := countingController(b)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if _, err := manager.controllerCall(context.Background(), http.MethodGet, "/version", nil, time.Second, nil); err != nil {
			b.Fatal(err)
		}
	}
	b.StopTimer()
	b.ReportMetric(float64(dials.Load())/float64(b.N), "dials/op")
}

func TestControllerPoolResetReachesTheNewSocketOwner(t *testing.T) {
	t.Parallel()
	socketPath := filepath.Join(t.TempDir(), "mihomo.sock")
	serve := func(version string) {
		listener, err := net.Listen("unix", socketPath)
		if err != nil {
			t.Fatal(err)
		}
		server := &http.Server{Handler: http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
			_, _ = writer.Write([]byte(`{"version":"` + version + `"}`))
		})}
		go func() { _ = server.Serve(listener) }()
		t.Cleanup(func() { _ = server.Close() })
	}
	version := func(pool *controllerPool) string {
		var answer struct {
			Version string `json:"version"`
		}
		if err := controllerGet(context.Background(), pool.client(socketPath, time.Second), "/version", &answer); err != nil {
			t.Fatal(err)
		}
		return answer.Version
	}
	var pool controllerPool
	serve("old")
	if got := version(&pool); got != "old" {
		t.Fatalf("version = %q, want old", got)
	}
	// A replacement Mihomo binds the path while the retired one keeps serving
	// the connections it already accepted.
	if err := os.Remove(socketPath); err != nil {
		t.Fatal(err)
	}
	serve("new")
	pool.reset()
	if got := version(&pool); got != "new" {
		t.Fatalf("after reset version = %q, want new", got)
	}
}

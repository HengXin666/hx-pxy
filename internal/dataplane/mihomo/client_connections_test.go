package mihomo

import (
	"context"
	"net"
	"net/http"
	"path/filepath"
	"testing"
)

// The client's 拓扑 page groups connections by the listener they entered by, so the
// snapshot carries Mihomo's inboundName, metadata type and inboundPort (a string there).
func TestManagerConnectionsCarriesInbound(t *testing.T) {
	t.Parallel()
	socketPath := filepath.Join(t.TempDir(), "mihomo.sock")
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet || request.URL.Path != "/connections" {
			http.NotFound(writer, request)
			return
		}
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"connections":[
			{"id":"a","chains":["hk01","select"],"rule":"MATCH","metadata":{"type":"Tun","inboundName":"DEFAULT-TUN","inboundPort":"0","host":"a.example","sourceIP":"192.168.250.93","sourcePort":"51000"}},
			{"id":"b","chains":["DIRECT"],"metadata":{"type":"HTTP","inboundName":"DEFAULT-MIXED","inboundPort":"7897","sourceIP":"fd00::2","sourcePort":"40000"}},
			{"id":"c","metadata":{}}
		]}`))
	})}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() {
		_ = server.Close()
		_ = listener.Close()
	})

	manager := &Manager{externalProcess: true, controllerSocket: socketPath, status: Status{Running: true}}
	snapshot, err := manager.Connections(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Items) != 3 {
		t.Fatalf("items = %+v", snapshot.Items)
	}
	a, b, c := snapshot.Items[0], snapshot.Items[1], snapshot.Items[2]
	if a.Inbound != "DEFAULT-TUN" || a.InboundType != "Tun" || a.InboundPort != 0 {
		t.Fatalf("tun connection = %+v", a)
	}
	if b.Inbound != "DEFAULT-MIXED" || b.InboundType != "HTTP" || b.InboundPort != 7897 {
		t.Fatalf("mixed connection = %+v", b)
	}
	if a.Source != "192.168.250.93:51000" || b.Source != "[fd00::2]:40000" || c.Source != "" {
		t.Fatalf("sources = %q %q %q", a.Source, b.Source, c.Source)
	}
	if c.Inbound != "" || c.InboundType != "" || c.InboundPort != 0 {
		t.Fatalf("connection without inbound = %+v", c)
	}
}

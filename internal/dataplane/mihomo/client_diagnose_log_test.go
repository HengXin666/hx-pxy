package mihomo

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

// testDiagDomain is the fixture domain for the diagnose-log cases: generic
// by default, overridable via HX_PXY_TEST_DIAG_DOMAIN so tests never
// hard-code a business domain.
func testDiagDomain() string {
	if domain := os.Getenv("HX_PXY_TEST_DIAG_DOMAIN"); domain != "" {
		return domain
	}
	return "example.com"
}

// The fixtures are Mihomo's own formats (tunnel/tunnel.go logMetadata and
// logMetadataErr, Metadata.SourceDetail, Chain.String).
func TestParseConnectionLogLine(t *testing.T) {
	domain := testDiagDomain()
	host := "host." + domain
	cases := []struct {
		line string
		want clientprofile.ConnectionLogEntry
	}{
		{"[TCP] 127.0.0.1:54321(hx-pxyd) --> " + host + ":443 match DomainSuffix(" + domain + ") using IOA-VM",
			clientprofile.ConnectionLogEntry{Network: "TCP", Source: "127.0.0.1:54321", Destination: host + ":443",
				Rule: "DomainSuffix", RulePayload: domain, Chains: []string{"IOA-VM"}}},
		{"[TCP] 127.0.0.1:54321(Google Chrome, uid=1000) --> a.example:443 match RuleSet(proxy) using 节点选择[[HK] 香港 01]",
			clientprofile.ConnectionLogEntry{Network: "TCP", Source: "127.0.0.1:54321", Destination: "a.example:443",
				Rule: "RuleSet", RulePayload: "proxy", Chains: []string{"[HK] 香港 01", "节点选择"}}},
		{"[TCP] [::1]:6000 --> 10.0.0.1:22 match IPCIDR(10.0.0.0/8) using [A] group[n1]",
			clientprofile.ConnectionLogEntry{Network: "TCP", Source: "[::1]:6000", Destination: "10.0.0.1:22",
				Rule: "IPCIDR", RulePayload: "10.0.0.0/8", Chains: []string{"n1", "[A] group"}}},
		{"[UDP] 192.168.1.5:5353 --> 8.8.8.8:53 match Match using DIRECT",
			clientprofile.ConnectionLogEntry{Network: "UDP", Source: "192.168.1.5:5353", Destination: "8.8.8.8:53",
				Rule: "Match", Chains: []string{"DIRECT"}}},
		{"[TCP] 127.0.0.1:1 --> a.example:443 using GLOBAL",
			clientprofile.ConnectionLogEntry{Network: "TCP", Source: "127.0.0.1:1", Destination: "a.example:443", Chains: []string{"GLOBAL"}}},
		{"[TCP] 127.0.0.1:1 --> a.example:443 doesn't match any rule using DIRECT",
			clientprofile.ConnectionLogEntry{Network: "TCP", Source: "127.0.0.1:1", Destination: "a.example:443", Chains: []string{"DIRECT"}}},
		{"[TCP] dial IOA-VM (match DomainSuffix/" + domain + ") 127.0.0.1:54321(hx-pxyd) --> " + host + ":443 error: EOF",
			clientprofile.ConnectionLogEntry{Network: "TCP", Source: "127.0.0.1:54321", Destination: host + ":443",
				Rule: "DomainSuffix", RulePayload: domain, Chains: []string{"IOA-VM"}, Error: "EOF"}},
		{"[TCP] dial 节点 选择 (match IPCIDR/10.0.0.0/8) 127.0.0.1:2(hx-pxyd, uid=1000) --> 10.1.2.3:443 error: dial tcp 1.2.3.4:443: i/o timeout",
			clientprofile.ConnectionLogEntry{Network: "TCP", Source: "127.0.0.1:2", Destination: "10.1.2.3:443",
				Rule: "IPCIDR", RulePayload: "10.0.0.0/8", Chains: []string{"节点 选择"}, Error: "dial tcp 1.2.3.4:443: i/o timeout"}},
		{"[TCP] dial DIRECT 127.0.0.1:3 --> a.example:443 error: connect: connection refused",
			clientprofile.ConnectionLogEntry{Network: "TCP", Source: "127.0.0.1:3", Destination: "a.example:443",
				Chains: []string{"DIRECT"}, Error: "connect: connection refused"}},
		{"[TCP] dial DIRECT Mihomo --> a.example:443 error: x",
			clientprofile.ConnectionLogEntry{Network: "TCP", Source: "Mihomo", Destination: "a.example:443", Chains: []string{"DIRECT"}, Error: "x"}},
	}
	for _, test := range cases {
		got, ok := parseConnectionLogLine(test.line)
		if !ok || got.Network != test.want.Network || got.Source != test.want.Source || got.Destination != test.want.Destination ||
			got.Rule != test.want.Rule || got.RulePayload != test.want.RulePayload || !slices.Equal(got.Chains, test.want.Chains) ||
			got.Error != test.want.Error {
			t.Errorf("parseConnectionLogLine(%q) = %+v, %v; want %+v", test.line, got, ok, test.want)
		}
	}
	for _, line := range []string{
		"[DNS] " + host + " --> 10.0.0.1",
		"[Metadata] parse failed: proxy x not found",
		"[TCP] 127.0.0.1:1 --> a.example:443",
		"[TCP] dial IOA-VM 127.0.0.1:1 --> a.example:443",
		"Start initial configuration in progress",
	} {
		if entry, ok := parseConnectionLogLine(line); ok {
			t.Errorf("parseConnectionLogLine(%q) = %+v, want no connection line", line, entry)
		}
	}
}

func TestOpenConnectionLogReadsConnectionLinesAtInfo(t *testing.T) {
	domain := testDiagDomain()
	host := "host." + domain
	socketPath := filepath.Join(t.TempDir(), "controller.sock")
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/logs" || request.URL.Query().Get("level") != "info" {
			http.NotFound(writer, request)
			return
		}
		connection, acceptErr := websocket.Accept(writer, request, nil)
		if acceptErr != nil {
			return
		}
		defer connection.CloseNow()
		for _, frame := range []string{
			`{"type":"info","payload":"[DNS] ` + host + ` --> 10.0.0.1"}`,
			`{"type":"warning","payload":"[TCP] dial IOA-VM (match DomainSuffix/` + domain + `) 127.0.0.1:54321(hx-pxyd) --> ` + host + `:443 error: EOF"}`,
		} {
			_ = connection.Write(request.Context(), websocket.MessageText, []byte(frame))
		}
		<-request.Context().Done()
	})}
	serveDone := make(chan error, 1)
	go func() { serveDone <- server.Serve(listener) }()
	t.Cleanup(func() {
		_ = server.Close()
		<-serveDone
	})
	manager := &Manager{controllerSocket: socketPath, process: &process{done: make(chan error)}, status: Status{Running: true}}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	reader, err := manager.OpenConnectionLog(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	entry, err := reader.Next(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if entry.Source != "127.0.0.1:54321" || entry.Error != "EOF" || !slices.Equal(entry.Chains, []string{"IOA-VM"}) {
		t.Fatalf("entry = %+v, want the dial error (the DNS line skipped)", entry)
	}
	stopped, stop := context.WithCancel(ctx)
	stop()
	if _, err := reader.Next(stopped); err == nil {
		t.Fatal("Next on a cancelled context returned no error")
	}
}

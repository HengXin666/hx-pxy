package clientprofile

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestPickConnectionLog(t *testing.T) {
	entries := []ConnectionLogEntry{
		{Source: "127.0.0.1:40000", Chains: []string{"hk01", "节点选择"}},
		{Source: "127.0.0.1:40001", Chains: []string{"IOA-VM"}, Error: "connect refused"},
		{Source: "127.0.0.1:40001", Chains: []string{"IOA-VM"}, Error: "EOF"},
		{Source: "127.0.0.1:40002", Chains: []string{"节点选择"}, Error: "timeout"},
		{Source: "127.0.0.1:40002", Chains: []string{"hk02", "节点选择"}},
	}
	cases := []struct {
		source, wantExit, wantError string
		found                       bool
	}{
		{"127.0.0.1:40000", "hk01", "", true},
		{"127.0.0.1:40001", "IOA-VM", "EOF", true},     // the last dial error
		{"127.0.0.1:40002", "hk02", "", true},          // a retry that succeeded
		{"[::ffff:127.0.0.1]:40000", "hk01", "", true}, // the same address, mapped
		{"127.0.0.1:1", "", "", false},
		{"", "", "", false},
	}
	for _, test := range cases {
		entry, found := pickConnectionLog(entries, test.source)
		if found != test.found || (found && (entry.Chains[0] != test.wantExit || entry.Error != test.wantError)) {
			t.Errorf("pickConnectionLog(%q) = %+v, %v", test.source, entry, found)
		}
	}
}

// sourceLogReader answers one log entry for each connection the test proxy
// saw, built from the connection's source like Mihomo's own lines.
type sourceLogReader struct {
	sources <-chan string
	entry   func(source string) ConnectionLogEntry
}

func (r sourceLogReader) Next(ctx context.Context) (ConnectionLogEntry, error) {
	select {
	case source := <-r.sources:
		return r.entry(source), nil
	case <-ctx.Done():
		return ConnectionLogEntry{}, ctx.Err()
	}
}
func (sourceLogReader) Close() error { return nil }

// deadExitProxy stands in for a listener whose exit cannot be dialled: it
// accepts the request, reports its source and closes (the client sees EOF).
func deadExitProxy(t *testing.T) (int, <-chan string) {
	t.Helper()
	sources := make(chan string, 8)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		select {
		case sources <- request.RemoteAddr:
		default:
		}
		hijacker, ok := writer.(http.Hijacker)
		if !ok {
			return
		}
		connection, _, err := hijacker.Hijack()
		if err == nil {
			_ = connection.Close()
		}
	}))
	t.Cleanup(server.Close)
	_, port, _ := net.SplitHostPort(server.Listener.Addr().String())
	number, _ := strconv.Atoi(port)
	return number, sources
}

// testDiagDomain mirrors the mihomo diagnose-log fixture: generic domain by
// default, overridable via HX_PXY_TEST_DIAG_DOMAIN.
func testDiagDomain() string {
	if domain := os.Getenv("HX_PXY_TEST_DIAG_DOMAIN"); domain != "" {
		return domain
	}
	return "example.com"
}

func TestDiagnoseNamesADeadExitFromTheLog(t *testing.T) {
	domain := testDiagDomain()
	const dialError = "connect failed: dial tcp 127.0.0.1:12639: connect: connection refused"
	cases := []struct {
		name, exit, verdict string
		nodeTested          bool
	}{
		{"node", "IOA-VM", VerdictNodeDown, true},
		{"direct", "DIRECT", VerdictTargetSlow, false},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			service, dataplane, _ := newTestService(t)
			ctx := context.Background()
			port, sources := deadExitProxy(t)
			if err := service.updateSettings(ctx, nil, func(settings *Settings) error {
				settings.Ports.Mixed, settings.Ports.Diagnose = port, port
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			dataplane.proxyDelays = map[string]int{test.exit: 0}
			dataplane.connectionLog = func(context.Context) (ConnectionLogReader, error) {
				return sourceLogReader{sources: sources, entry: func(source string) ConnectionLogEntry {
					return ConnectionLogEntry{Network: "TCP", Source: source, Destination: "host." + domain + ":80",
						Rule: "DomainSuffix", RulePayload: domain, Chains: []string{test.exit}, Error: dialError}
				}}, nil
			}

			result, err := service.Diagnose(ctx, DiagnoseRequest{URL: "http://127.0.0.1:9/"})
			if err != nil {
				t.Fatal(err)
			}
			if result.Verdict != test.verdict || result.Node != test.exit || result.Rule != "DomainSuffix" ||
				result.RulePayload != domain || !strings.Contains(result.Summary, dialError) {
				t.Fatalf("result = %+v", result)
			}
			if test.nodeTested && !strings.Contains(result.Summary, test.exit) {
				t.Fatalf("summary %q does not name the exit", result.Summary)
			}
			for _, stage := range result.Stages {
				switch stage.Name {
				case StageRequest:
					if stage.OK || !strings.Contains(stage.Detail, dialError) {
						t.Fatalf("request stage = %+v, want the dial error", stage)
					}
				case StageNode204:
					if stage.Skipped == test.nodeTested || stage.OK {
						t.Fatalf("node stage = %+v, tested %v", stage, test.nodeTested)
					}
				}
			}
		})
	}
}

func TestDiagnoseWithoutALogStream(t *testing.T) {
	service, _, _ := newTestService(t)
	if collector := service.startConnectionLog(context.Background()); collector != nil {
		t.Fatal("a stream that does not open gives no collector")
	}
	var none *logCollector
	if entries := none.stop(context.Background(), time.Millisecond); entries != nil {
		t.Fatalf("nil collector collected %v", entries)
	}
}

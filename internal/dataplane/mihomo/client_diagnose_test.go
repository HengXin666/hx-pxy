package mihomo

import (
	"context"
	"net"
	"net/http"
	"path/filepath"
	"slices"
	"sort"
	"sync"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

// fakeController serves the control socket for one test: GET /connections,
// DELETE /connections/{id}, GET /version and GET /dns/query.
func fakeController(t *testing.T, connections string) (*Manager, func() []string) {
	t.Helper()
	socketPath := filepath.Join(t.TempDir(), "mihomo.sock")
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var deleted []string
	mux := http.NewServeMux()
	mux.HandleFunc("GET /connections", func(writer http.ResponseWriter, _ *http.Request) {
		_, _ = writer.Write([]byte(connections))
	})
	mux.HandleFunc("DELETE /connections/{id}", func(writer http.ResponseWriter, request *http.Request) {
		mu.Lock()
		deleted = append(deleted, request.PathValue("id"))
		mu.Unlock()
		if request.PathValue("id") == "gone" {
			http.NotFound(writer, request)
			return
		}
		writer.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /version", func(writer http.ResponseWriter, _ *http.Request) {
		_, _ = writer.Write([]byte(`{"meta":true,"version":"v1.19.29"}`))
	})
	mux.HandleFunc("GET /dns/query", func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Query().Get("type") == "A" {
			_, _ = writer.Write([]byte(`{"Answer":[{"type":5,"data":"cname.example."},{"type":1,"data":"198.18.0.7"}]}`))
			return
		}
		_, _ = writer.Write([]byte(`{"Answer":[{"type":28,"data":"2001:db8::1"}]}`))
	})
	server := &http.Server{Handler: mux}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() {
		_ = server.Close()
		_ = listener.Close()
	})
	manager := &Manager{externalProcess: true, controllerSocket: socketPath, status: Status{Running: true}}
	return manager, func() []string {
		mu.Lock()
		defer mu.Unlock()
		out := append([]string(nil), deleted...)
		sort.Strings(out)
		return out
	}
}

func TestCloseConnectionsViaClosesOnlyThatGroup(t *testing.T) {
	t.Parallel()
	manager, deleted := fakeController(t, `{"connections":[
		{"id":"a","chains":["hk01","节点选择"]},
		{"id":"b","chains":["DIRECT"]},
		{"id":"c","chains":["jp02","自动","节点选择"]},
		{"id":"gone","chains":["hk01","节点选择"]},
		{"id":"d","chains":["hk01","流媒体"]}
	]}`)
	closed, err := manager.CloseConnectionsVia(context.Background(), "节点选择", "")
	if err != nil {
		t.Fatal(err)
	}
	if closed != 3 || !slices.Equal(deleted(), []string{"a", "c", "gone"}) {
		t.Fatalf("closed %d, deleted %v; want a, c and the one that closed meanwhile", closed, deleted())
	}
}

// A switch from hk01 to 自动 closes what still goes through hk01 and keeps
// what programs already opened through the new member (#254).
func TestCloseConnectionsViaKeepsTheNewMember(t *testing.T) {
	t.Parallel()
	manager, deleted := fakeController(t, `{"connections":[
		{"id":"old","chains":["hk01","节点选择"]},
		{"id":"new","chains":["jp02","自动","节点选择"]},
		{"id":"via-other","chains":["hk01","流媒体","节点选择"]},
		{"id":"other","chains":["hk01","流媒体"]},
		{"id":"direct","chains":["DIRECT"]}
	]}`)
	closed, err := manager.CloseConnectionsVia(context.Background(), "节点选择", "hk01")
	if err != nil {
		t.Fatal(err)
	}
	if closed != 1 || !slices.Equal(deleted(), []string{"old"}) {
		t.Fatalf("closed %d, deleted %v; want only old", closed, deleted())
	}
}

func TestChainVia(t *testing.T) {
	t.Parallel()
	cases := []struct {
		chains          []string
		group, previous string
		want            bool
	}{
		{[]string{"hk01", "G"}, "G", "hk01", true},
		{[]string{"jp02", "G"}, "G", "hk01", false},
		{[]string{"hk01", "sub", "G"}, "G", "sub", true},
		{[]string{"hk01", "sub", "G"}, "G", "hk01", false},
		{[]string{"G"}, "G", "hk01", false},
		{[]string{"G"}, "G", "", true},
		{[]string{"hk01", "H"}, "G", "", false},
		{nil, "G", "", false},
	}
	for _, test := range cases {
		if got := chainVia(test.chains, test.group, test.previous); got != test.want {
			t.Errorf("chainVia(%v, %q, %q) = %v, want %v", test.chains, test.group, test.previous, got, test.want)
		}
	}
}

func TestDiagnoseControllerCalls(t *testing.T) {
	t.Parallel()
	manager, _ := fakeController(t, `{"connections":[]}`)
	version, err := manager.ControllerPing(context.Background())
	if err != nil || version != "v1.19.29" {
		t.Fatalf("ping = %q, %v", version, err)
	}
	answers, err := manager.DNSQuery(context.Background(), "example.com")
	if err != nil || !slices.Equal(answers, []string{"198.18.0.7", "2001:db8::1"}) {
		t.Fatalf("dns = %v, %v", answers, err)
	}
}

func TestCompileAddsDiagnoseListenerOnlyWhenEnabled(t *testing.T) {
	compiler, err := NewCompiler(clientTestRepository(t), plaintextCipher{})
	if err != nil {
		t.Fatal(err)
	}
	document := clientTestDocument()
	compiler.SetClientSource(staticClientSource{document: document})
	plain, err := compiler.Compile(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	decoded := decodeDocument(t, plain.YAML)
	if hasNamed(decoded["listeners"], clientprofile.DiagnoseListener) || !slices.Contains(toStringList(decoded["rules"]), clientProcessRule) {
		t.Fatalf("before a diagnosis: listeners=%v rules=%v", decoded["listeners"], decoded["rules"])
	}
	document.Ports.Diagnose = 45125
	compiler.SetClientSource(staticClientSource{document: document})
	compiled, err := compiler.Compile(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	decoded = decodeDocument(t, compiled.YAML)
	var listener map[string]any
	for _, entry := range listOf(decoded["listeners"]) {
		if entryName(entry) == clientprofile.DiagnoseListener {
			listener = entry.(map[string]any)
		}
	}
	if listener == nil || listener["listen"] != "127.0.0.1" || listener["port"] != 45125 || listener["proxy"] != nil {
		t.Fatalf("diagnosis listener = %v; it must follow the rules (no proxy)", listener)
	}
	rules := toStringList(decoded["rules"])
	if rules[0] != diagnoseProcessRule || slices.Contains(rules, clientProcessRule) {
		t.Fatalf("rules = %v; the process rule must spare the diagnosis listener", rules[:2])
	}
	if len(compiled.ClientRuleSources) != len(rules) {
		t.Fatalf("rule sources %d, rules %d", len(compiled.ClientRuleSources), len(rules))
	}
	document.Ports.Diagnose = document.Ports.Mixed
	compiler.SetClientSource(staticClientSource{document: document})
	if _, err := compiler.Compile(context.Background()); err == nil {
		t.Fatal("a diagnosis port equal to the mixed port must fail")
	}
}

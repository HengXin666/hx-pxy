package mihomo

import (
	"bytes"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"gopkg.in/yaml.v3"
)

// occupyPort holds a free loopback port for the test and returns it.
func occupyPort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	return listener.Addr().(*net.TCPAddr).Port
}

// portDocument compiles a small document the way the compiler does: a map
// encoded by yaml.Marshal, so keys arrive sorted.
func portDocument(t *testing.T, mixed, socks, listenerA, listenerB int) Compiled {
	t.Helper()
	document := map[string]any{
		"mode":       "rule",
		"mixed-port": mixed,
		"socks-port": socks,
		"allow-lan":  false,
		"listeners": []map[string]any{
			{"name": "in-a", "type": "mixed", "listen": "127.0.0.1", "port": listenerA},
			{"name": "in-b", "type": "mixed", "listen": "127.0.0.1", "port": listenerB},
		},
		"rules": []string{"IN-NAME,in-a,DIRECT", "MATCH,DIRECT"},
	}
	encoded, err := yaml.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	return Compiled{YAML: encoded, Endpoints: []Endpoint{
		{ID: "a", Name: "listener a", Kind: "mixed", BindAddress: "127.0.0.1", Port: listenerA},
		{ID: "b", Name: "listener b", Kind: "mixed", BindAddress: "127.0.0.1", Port: listenerB},
		{ID: "client-mixed", Name: "client mixed", Kind: "mixed", BindAddress: "127.0.0.1", Port: mixed},
		{ID: "client-socks", Name: "client socks", Kind: "socks", BindAddress: "127.0.0.1", Port: socks},
	}}
}

func topLevel(t *testing.T, document []byte) ([]string, map[string]any) {
	t.Helper()
	var node yaml.Node
	if err := yaml.Unmarshal(document, &node); err != nil {
		t.Fatal(err)
	}
	var keys []string
	for index := 0; index < len(node.Content[0].Content); index += 2 {
		keys = append(keys, node.Content[0].Content[index].Value)
	}
	values := map[string]any{}
	if err := yaml.Unmarshal(document, &values); err != nil {
		t.Fatal(err)
	}
	return keys, values
}

// Clash Verge holds the client mixed port: it moves to the next free port
// that no other endpoint uses, the key keeps its place, nothing else changes.
func TestDegradeMovesATakenClientPort(t *testing.T) {
	mixed := occupyPort(t)
	socks := mixed + 1 // the next port is the document's own: the move skips it
	if !bindable("127.0.0.1", socks) {
		t.Skipf("port %d is taken on this host", socks)
	}
	compiled := portDocument(t, mixed, socks, reservePort(t), reservePort(t))
	before, _ := topLevel(t, compiled.YAML)

	degraded, conflicts, err := degradeTakenPorts(compiled, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(conflicts) != 1 || conflicts[0].Port != mixed || conflicts[0].Endpoint != "client mixed" {
		t.Fatalf("conflicts = %+v, want the client mixed port", conflicts)
	}
	moved := conflicts[0].MovedTo
	if moved <= socks || moved > mixed+maxPortMoves {
		t.Fatalf("moved to %d, want above %d (the socks port) within the bound", moved, socks)
	}
	if runtime.GOOS == "linux" && conflicts[0].PID != os.Getpid() {
		t.Fatalf("owner pid = %d, want this test process %d", conflicts[0].PID, os.Getpid())
	}
	after, values := topLevel(t, degraded.YAML)
	if !slices.Equal(before, after) {
		t.Fatalf("key order changed: %v -> %v", before, after)
	}
	if values["mixed-port"] != moved || values["socks-port"] != socks {
		t.Fatalf("ports = mixed %v socks %v, want %d %d", values["mixed-port"], values["socks-port"], moved, socks)
	}
	if len(degraded.Endpoints) != 4 || degraded.Endpoints[2].Port != moved {
		t.Fatalf("endpoints = %+v, want the client mixed endpoint on %d", degraded.Endpoints, moved)
	}
	if compiled.Endpoints[2].Port != mixed {
		t.Fatal("degrade changed the caller's endpoints")
	}
}

// A server listener whose port is taken is left out; the others stay.
func TestDegradeLeavesOutATakenListener(t *testing.T) {
	taken := occupyPort(t)
	free := reservePort(t)
	compiled := portDocument(t, reservePort(t), reservePort(t), taken, free)

	degraded, conflicts, err := degradeTakenPorts(compiled, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(conflicts) != 1 || conflicts[0].Port != taken || conflicts[0].MovedTo != 0 {
		t.Fatalf("conflicts = %+v, want listener a left out", conflicts)
	}
	_, values := topLevel(t, degraded.YAML)
	listeners, _ := values["listeners"].([]any)
	if len(listeners) != 1 || listeners[0].(map[string]any)["port"] != free {
		t.Fatalf("listeners = %v, want only the one on %d", listeners, free)
	}
	for _, endpoint := range degraded.Endpoints {
		if endpoint.Port == taken {
			t.Fatalf("endpoints still carry the taken port: %+v", degraded.Endpoints)
		}
	}
	if len(degraded.Endpoints) != 3 {
		t.Fatalf("endpoints = %+v, want three", degraded.Endpoints)
	}
}

// A taken entry hub port still fails, so Apply falls back to the document
// without the hub.
func TestDegradeFailsOnATakenEntryHub(t *testing.T) {
	taken := occupyPort(t)
	compiled := portDocument(t, reservePort(t), reservePort(t), reservePort(t), reservePort(t))
	compiled.Endpoints = append(compiled.Endpoints, Endpoint{ID: "entry-hub", Name: EntryHubListenerName, BindAddress: "127.0.0.1", Port: taken})
	if _, _, err := degradeTakenPorts(compiled, nil); err == nil {
		t.Fatal("degrade accepted a taken entry hub port")
	}
}

// Ports our running data plane owns are not conflicts: a same-port bind
// change must not move or drop them, and the document stays byte for byte.
func TestDegradeKeepsPortsWeOwn(t *testing.T) {
	ours := occupyPort(t)
	compiled := portDocument(t, ours, reservePort(t), reservePort(t), reservePort(t))
	manager := &Manager{
		lastCompiled: Compiled{Endpoints: []Endpoint{{BindAddress: "0.0.0.0", Port: ours}}},
		process:      &process{},
		logger:       slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	degraded, conflicts, err := manager.degradeTakenPortsLocked(compiled)
	if err != nil || len(conflicts) != 0 || !bytes.Equal(degraded.YAML, compiled.YAML) {
		t.Fatalf("degrade of an owned port = %v %+v, want unchanged", err, conflicts)
	}
}

// A Mihomo adopted from the previous hx-pxyd holds the client ports of the
// last active file (top-level mixed-port / socks-port, not listeners): they
// are ours, so the first Apply of a restarted hx-pxyd keeps them instead of
// moving the mixed port away for a supervisor tick (2026-12-28 VM run).
func TestDegradeKeepsAdoptedClientPorts(t *testing.T) {
	mixed, socks := occupyPort(t), occupyPort(t)
	compiled := portDocument(t, mixed, socks, reservePort(t), reservePort(t))
	active := filepath.Join(t.TempDir(), "active.yaml")
	if err := os.WriteFile(active, compiled.YAML, 0o600); err != nil {
		t.Fatal(err)
	}
	manager := &Manager{
		activePath: active,
		process:    &process{origin: adopted},
		logger:     slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	degraded, conflicts, err := manager.degradeTakenPortsLocked(compiled)
	if err != nil || len(conflicts) != 0 || !bytes.Equal(degraded.YAML, compiled.YAML) {
		t.Fatalf("degrade of an adopted Mihomo's client ports = %v %+v, want unchanged", err, conflicts)
	}
}

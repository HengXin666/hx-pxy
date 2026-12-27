package mihomo

import (
	"context"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

// clashLikeDocument is a client profile as a Clash subscription ships it:
// fake-ip DNS on 198.18.0.1/16, the range Clash Verge's own core uses too.
func clashLikeDocument(tun bool) clientprofile.Document {
	document := clientTestDocument()
	document.TUN = tun
	document.Config["dns"] = map[string]any{
		"enable": true, "enhanced-mode": "fake-ip", "fake-ip-range": "198.18.0.1/16",
		"fake-ip-filter": []any{"*.lan"}, "nameserver": []any{"223.5.5.5"},
	}
	return document
}

func compileCoexist(t *testing.T, document clientprofile.Document, foreign []string, client bool) (Compiled, map[string]any) {
	t.Helper()
	compiler, err := NewCompiler(clientTestRepository(t), plaintextCipher{})
	if err != nil {
		t.Fatal(err)
	}
	compiler.setEgressInterface("wlo1")
	if client {
		compiler.SetClientSource(staticClientSource{document: document})
	}
	compiler.foreignTUNs = func() []string { return foreign }
	compiler.tunCapable = func() bool { return true }
	compiled, err := compiler.Compile(context.Background())
	if err != nil {
		t.Fatalf("Compile() = %v", err)
	}
	return compiled, decodeDocument(t, compiled.YAML)
}

// Clash Verge's TUN owns the default route: the client document must not pin
// the outbound to wlo1 (Clash's fake-ip answers would leave on the LAN and
// time out) and must not run fake-ip on the range Clash uses.
func TestClientDocumentCoexistsWithAForeignTUN(t *testing.T) {
	for _, tun := range []bool{false, true} {
		document := clashLikeDocument(tun)
		compiled, out := compileCoexist(t, document, []string{"Mihomo"}, true)
		if _, pinned := out["interface-name"]; pinned {
			t.Fatalf("tun=%v: interface-name = %v, want none while a foreign TUN owns the default route", tun, out["interface-name"])
		}
		dns := out["dns"].(map[string]any)
		if dns["enhanced-mode"] != coexistDNSMode {
			t.Fatalf("tun=%v: dns enhanced-mode = %v, want %s", tun, dns["enhanced-mode"], coexistDNSMode)
		}
		for key := range dns {
			if strings.HasPrefix(key, "fake-ip-") {
				t.Fatalf("tun=%v: dns keeps %s = %v, want no fake-ip pool next to the foreign TUN", tun, key, dns[key])
			}
		}
		if dns["enable"] != true || !slices.Equal(dns["nameserver"].([]any), []any{"223.5.5.5"}) {
			t.Fatalf("tun=%v: dns = %v, want the profile's resolver kept", tun, dns)
		}
		if tunBlock := out["tun"].(map[string]any); tunBlock["enable"] != false {
			t.Fatalf("tun=%v: tun = %v, want off next to the foreign TUN", tun, tunBlock)
		}
		want := Coexist{Reason: CoexistForeignTUN, Foreign: []string{"Mihomo"}, SkippedInterface: "wlo1",
			DNSMode: coexistDNSMode, FakeIPRange: "198.18.0.1/16"}
		if !compiled.Coexist.equal(want) {
			t.Fatalf("tun=%v: Coexist = %+v, want %+v", tun, compiled.Coexist, want)
		}
		// The profile's own map is not edited in place.
		if original := document.Config["dns"].(map[string]any); original["enhanced-mode"] != "fake-ip" || original["fake-ip-range"] == nil {
			t.Fatalf("tun=%v: profile dns edited in place: %v", tun, original)
		}
	}
}

// Without a foreign TUN nothing changes: outbound pinned, the profile's
// fake-ip kept.
func TestClientDocumentWithoutAForeignTUNKeepsItsOutboundAndDNS(t *testing.T) {
	for _, tun := range []bool{false, true} {
		compiled, out := compileCoexist(t, clashLikeDocument(tun), nil, true)
		if out["interface-name"] != "wlo1" {
			t.Fatalf("tun=%v: interface-name = %v, want wlo1", tun, out["interface-name"])
		}
		dns := out["dns"].(map[string]any)
		if dns["enhanced-mode"] != "fake-ip" || dns["fake-ip-range"] != "198.18.0.1/16" {
			t.Fatalf("tun=%v: dns = %v, want the profile's fake-ip kept", tun, dns)
		}
		if compiled.Coexist.active() {
			t.Fatalf("tun=%v: Coexist = %+v, want none", tun, compiled.Coexist)
		}
	}
}

// A profile that already resolves with enhanced-mode normal keeps it.
func TestCoexistKeepsNormalDNSMode(t *testing.T) {
	document := clashLikeDocument(false)
	document.Config["dns"] = map[string]any{"enable": true, "enhanced-mode": "normal"}
	compiled, out := compileCoexist(t, document, []string{"Mihomo"}, true)
	if dns := out["dns"].(map[string]any); dns["enhanced-mode"] != "normal" || compiled.Coexist.DNSMode != "" {
		t.Fatalf("dns = %v coexist = %+v, want normal kept", dns, compiled.Coexist)
	}
	if _, pinned := out["interface-name"]; pinned {
		t.Fatalf("interface-name = %v, want none", out["interface-name"])
	}
}

// The server profile has no client layer; its egress pin is not the
// client's to drop.
func TestServerDocumentKeepsItsEgressNextToAForeignTUN(t *testing.T) {
	compiled, out := compileCoexist(t, clientprofile.Document{}, []string{"Mihomo"}, false)
	if out["interface-name"] != "wlo1" || compiled.Coexist.active() {
		t.Fatalf("interface-name = %v coexist = %+v, want wlo1 and no coexistence", out["interface-name"], compiled.Coexist)
	}
}

// The coexisting document is one Mihomo accepts (`mihomo -t`), when the
// pinned Mihomo is on PATH.
func TestCoexistDocumentValidatesWithMihomo(t *testing.T) {
	binary, err := exec.LookPath("mihomo")
	if err != nil {
		t.Skip("mihomo is not available")
	}
	document := clashLikeDocument(true)
	compiled, _ := compileCoexist(t, document, []string{"Mihomo"}, true)
	directory := t.TempDir()
	path := filepath.Join(directory, "config.yaml")
	if err := os.WriteFile(path, compiled.YAML, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, binary, "-t", "-d", directory, "-f", path).CombinedOutput()
	if err != nil {
		t.Fatalf("mihomo -t = %v\n%s", err, output)
	}
}

// With the client TUN off, Clash Verge starting or quitting later must
// switch the running document's coexistence on the next supervisor tick,
// and /status must say which mode runs.
func TestSupervisorFollowsAForeignTUNWithTheClientTUNOff(t *testing.T) {
	manager, _, _ := newSupervisedManager(t, reservePort(t))
	reads := 0
	document := clashLikeDocument(false)
	document.Ports = clientprofile.Ports{Mixed: reservePort(t)}
	manager.compiler.SetClientSource(countingClientSource{reads: &reads, document: document})
	var foreign []string
	manager.compiler.foreignTUNs = func() []string { return foreign }
	ctx := context.Background()
	if err := manager.Apply(ctx); err != nil {
		t.Fatalf("Apply() = %v", err)
	}
	if status := manager.ClientStatus(); !status.Running || status.Coexist != "" {
		t.Fatalf("client status = %+v, want running without coexistence", status)
	}
	applied := reads
	manager.superviseOnce(ctx)
	if reads != applied {
		t.Fatalf("supervisor compiled again with nothing changed")
	}

	foreign = []string{"Mihomo"}
	manager.superviseOnce(ctx)
	if reads != applied+1 {
		t.Fatalf("compiles after a foreign TUN came up = %d, want one", reads-applied)
	}
	status := manager.Status()
	if status.Coexist.Reason != CoexistForeignTUN || status.Coexist.DNSMode != coexistDNSMode {
		t.Fatalf("status coexist = %+v, want foreign_tun with %s", status.Coexist, coexistDNSMode)
	}
	if manager.ClientStatus().Coexist != CoexistForeignTUN {
		t.Fatalf("client status coexist = %q, want %q", manager.ClientStatus().Coexist, CoexistForeignTUN)
	}
	manager.superviseOnce(ctx)
	if reads != applied+1 {
		t.Fatalf("supervisor compiled again while the foreign TUN stays up")
	}

	foreign = nil
	manager.superviseOnce(ctx)
	if reads != applied+2 || manager.Status().Coexist.active() {
		t.Fatalf("after the foreign TUN went: compiles = %d coexist = %+v, want one more and none",
			reads-applied, manager.Status().Coexist)
	}
}

// Clash Verge holds the configured mixed port: the data plane moves to the
// next free one, and the client status reports the port it really serves
// (the status said 12333 while Mihomo listened on 12334).
func TestClientStatusReportsTheMovedClientPort(t *testing.T) {
	blocker, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer blocker.Close()
	taken := blocker.Addr().(*net.TCPAddr).Port
	manager, _, _ := newSupervisedManager(t, reservePort(t))
	document := clashLikeDocument(false)
	document.Ports = clientprofile.Ports{Mixed: taken}
	manager.compiler.SetClientSource(staticClientSource{document: document})
	manager.compiler.foreignTUNs = func() []string { return nil }
	if err := manager.Apply(context.Background()); err != nil {
		t.Fatalf("Apply() with the mixed port taken = %v", err)
	}
	conflicts := manager.Status().Conflicts
	if len(conflicts) != 1 || conflicts[0].MovedTo == 0 {
		t.Fatalf("conflicts = %+v, want the mixed port moved", conflicts)
	}
	ports := manager.ClientStatus().Ports
	if !ports.Known || ports.Mixed != conflicts[0].MovedTo || ports.Mixed == taken {
		t.Fatalf("client status ports = %+v, want the moved port %d, not %d", ports, conflicts[0].MovedTo, taken)
	}
}

func TestBoundClientPortsReadTheServedEndpoints(t *testing.T) {
	if ports := boundClientPorts(Status{}); ports.Known {
		t.Fatalf("ports while nothing runs = %+v, want unknown", ports)
	}
	status := Status{Running: true, ActiveListeners: []Endpoint{
		{ID: "listener-1", Port: 30001}, {ID: "client-mixed", Port: 12334}, {ID: "client-socks", Port: 2335},
	}}
	ports := boundClientPorts(status)
	if want := (clientprofile.DataplanePorts{Known: true, Mixed: 12334, Socks: 2335}); ports != want {
		t.Fatalf("ports = %+v, want %+v", ports, want)
	}
}

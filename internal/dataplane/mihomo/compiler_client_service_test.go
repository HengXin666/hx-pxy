package mihomo

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
	"gopkg.in/yaml.v3"
)

// serviceRoleDocument is a Clash profile shipping everything that takes over
// a desktop: a TUN with DNS hijack, fake-ip DNS answering on :53, iptables
// redirection. Compose already turned the TUN switch off for the service role.
func serviceRoleDocument() clientprofile.Document {
	document := clashLikeDocument(false)
	document.Service = true
	document.Config["tun"] = map[string]any{"enable": true, "stack": "mixed", "dns-hijack": []any{"any:53"}, "auto-route": true}
	document.Config["dns"].(map[string]any)["listen"] = "0.0.0.0:53"
	document.Config["iptables"] = map[string]any{"enable": true, "inbound-interface": "lo"}
	document.Config["interface-name"] = "eth0"
	return document
}

// The service role's document takes nothing over, with or without another
// program's TUN on the default route.
func TestServiceRoleDocumentTakesNothingOver(t *testing.T) {
	for _, foreign := range [][]string{nil, {"Mihomo"}} {
		compiled, out := compileCoexist(t, serviceRoleDocument(), foreign, true)
		if tun := out["tun"].(map[string]any); tun["enable"] != false || len(tun) != 1 {
			t.Fatalf("foreign=%v: tun = %v, want only enable: false", foreign, tun)
		}
		for _, key := range []string{"interface-name", "iptables", "ebpf", "routing-mark"} {
			if value, ok := out[key]; ok {
				t.Fatalf("foreign=%v: %s = %v, want none in the service role", foreign, key, value)
			}
		}
		dns := out["dns"].(map[string]any)
		if _, listens := dns["listen"]; listens || dns["enhanced-mode"] != coexistDNSMode {
			t.Fatalf("foreign=%v: dns = %v, want no listen and %s", foreign, dns, coexistDNSMode)
		}
		encoded, err := yaml.Marshal(out)
		if err != nil {
			t.Fatal(err)
		}
		for _, word := range []string{"dns-hijack", "fake-ip", "auto-route", "auto-redirect", ":53"} {
			if strings.Contains(string(encoded), word) {
				t.Fatalf("foreign=%v: document contains %q:\n%s", foreign, word, encoded)
			}
		}
		if compiled.Coexist.Reason != CoexistServiceRole || compiled.ClientTUN || compiled.TUNDevice != "" {
			t.Fatalf("foreign=%v: coexist = %+v clientTUN = %v device = %q", foreign, compiled.Coexist, compiled.ClientTUN, compiled.TUNDevice)
		}
	}
}

// A service-role document never reads as stale against the host's TUNs:
// that would re-apply it in a loop.
func TestServiceRoleDocumentIsNeverCoexistStale(t *testing.T) {
	compiled, _ := compileCoexist(t, serviceRoleDocument(), nil, true)
	manager := &Manager{compiler: &Compiler{foreignTUNs: func() []string { return []string{"Mihomo"} }}, lastCompiled: compiled}
	if manager.coexistStaleLocked() {
		t.Fatal("service role document is stale next to a foreign TUN")
	}
	manager.compiler.foreignTUNs = func() []string { return nil }
	if manager.coexistStaleLocked() {
		t.Fatal("service role document is stale without a foreign TUN")
	}
}

// The service-role document is one Mihomo accepts (`mihomo -t`), when the
// pinned Mihomo is on PATH.
func TestServiceRoleDocumentValidatesWithMihomo(t *testing.T) {
	binary, err := exec.LookPath("mihomo")
	if err != nil {
		t.Skip("mihomo is not available")
	}
	compiled, _ := compileCoexist(t, serviceRoleDocument(), []string{"Mihomo"}, true)
	directory := t.TempDir()
	path := filepath.Join(directory, "config.yaml")
	if err := os.WriteFile(path, compiled.YAML, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if output, err := exec.CommandContext(ctx, binary, "-t", "-d", directory, "-f", path).CombinedOutput(); err != nil {
		t.Fatalf("mihomo -t = %v\n%s", err, output)
	}
}

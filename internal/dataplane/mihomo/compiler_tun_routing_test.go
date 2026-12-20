package mihomo

import (
	"context"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
	"github.com/HengXin666/hx-pxy/internal/store"
	"github.com/HengXin666/hx-pxy/internal/systemsettings"
)

// Mihomo's auto-route defaults (table 2022, rules 9000-9010) are what Clash
// Verge's core uses too; hx-pxy's TUN must sit elsewhere so stopping one
// client does not delete the other's ip rules.
func assertOwnTUNRouting(t *testing.T, tun map[string]any) {
	t.Helper()
	table, _ := tun["iproute2-table-index"].(int)
	rule, _ := tun["iproute2-rule-index"].(int)
	if table == 0 || table == 2022 || rule == 0 || rule == 9000 {
		t.Fatalf("tun iproute2 table/rule = %v/%v, want hx-pxy's own, not Mihomo's 2022/9000", tun["iproute2-table-index"], tun["iproute2-rule-index"])
	}
	if rule <= tunBypassRulePriority || (rule <= 9010 && rule+10 >= 9000) {
		t.Fatalf("rule range %d-%d must follow the bypass rules (%d) and miss 9000-9010", rule, rule+10, tunBypassRulePriority)
	}
}

func TestClientTUNUsesItsOwnPolicyRouting(t *testing.T) {
	document := clientTestDocument()
	_, out := compileClientBypass(t, document)
	tun := out["tun"].(map[string]any)
	if tun["enable"] != true {
		t.Fatalf("tun = %v, want enabled", tun)
	}
	assertOwnTUNRouting(t, tun)
}

func TestServerTUNUsesItsOwnPolicyRouting(t *testing.T) {
	settings := systemsettings.Default()
	settings.TUN = &systemsettings.TUNSettings{Enabled: true, ProxyGroupID: "g"}
	tun, _, err := compileTUN(settings, []store.ProxyGroupRecord{{ID: "g", Name: "exit", Enabled: true}})
	if err != nil {
		t.Fatal(err)
	}
	assertOwnTUNRouting(t, tun)
}

// A TUN switch stored while no other TUN was up must not bring hx-pxy's TUN
// up next to a foreign one (Clash Verge's "Mihomo") on a later Apply.
func TestClientTUNStaysOffWhileAForeignTUNIsUp(t *testing.T) {
	compiler, err := NewCompiler(clientTestRepository(t), plaintextCipher{})
	if err != nil {
		t.Fatal(err)
	}
	compiler.SetClientSource(staticClientSource{document: clientTestDocument()})
	compiler.foreignTUNs = func() []string { return []string{"Mihomo"} }
	compiled, err := compiler.Compile(context.Background())
	if err != nil {
		t.Fatalf("Compile() = %v", err)
	}
	out := decodeDocument(t, compiled.YAML)
	if tun := out["tun"].(map[string]any); tun["enable"] != false || compiled.TUNDevice != "" {
		t.Fatalf("tun = %v device = %q, want TUN off while a foreign TUN is up", tun, compiled.TUNDevice)
	}
	if compiled.TUNWithheld != clientprofile.TUNReasonForeignTUN {
		t.Fatalf("TUNWithheld = %q, want %q", compiled.TUNWithheld, clientprofile.TUNReasonForeignTUN)
	}

	compiler.foreignTUNs = func() []string { return nil }
	if compiled, err = compiler.Compile(context.Background()); err != nil {
		t.Fatalf("Compile() = %v", err)
	}
	if compiled.TUNDevice != managedTUNDevice || compiled.TUNWithheld != "" {
		t.Fatalf("device = %q withheld = %q, want the TUN back once the foreign TUN is gone", compiled.TUNDevice, compiled.TUNWithheld)
	}
}

// #51 R5: an AppImage update replaces the Mihomo binary with a new inode that
// lacks the setcap CAP_NET_ADMIN. The stored TUN switch must not keep the
// whole document from applying: the TUN is left off, the reason is
// no_capability, and every port the profile asks for is still there.
func TestClientTUNStaysOffWhileMihomoLacksCapability(t *testing.T) {
	compiler, err := NewCompiler(clientTestRepository(t), plaintextCipher{})
	if err != nil {
		t.Fatal(err)
	}
	compiler.SetClientSource(staticClientSource{document: clientTestDocument()})
	capable := false
	compiler.tunCapable = func() bool { return capable }
	compiled, err := compiler.Compile(context.Background())
	if err != nil {
		t.Fatalf("Compile() = %v", err)
	}
	out := decodeDocument(t, compiled.YAML)
	if tun := out["tun"].(map[string]any); tun["enable"] != false || compiled.TUNDevice != "" {
		t.Fatalf("tun = %v device = %q, want TUN off without CAP_NET_ADMIN", tun, compiled.TUNDevice)
	}
	if compiled.TUNWithheld != clientprofile.TUNReasonNoCapability {
		t.Fatalf("TUNWithheld = %q, want %q", compiled.TUNWithheld, clientprofile.TUNReasonNoCapability)
	}
	if out["mixed-port"] != 7897 || out["socks-port"] != 7898 {
		t.Fatalf("mixed-port = %v socks-port = %v, want the profile ports kept", out["mixed-port"], out["socks-port"])
	}

	capable = true
	if compiled, err = compiler.Compile(context.Background()); err != nil {
		t.Fatalf("Compile() = %v", err)
	}
	if compiled.TUNDevice != managedTUNDevice || compiled.TUNWithheld != "" {
		t.Fatalf("device = %q withheld = %q, want the TUN back once the capability is granted", compiled.TUNDevice, compiled.TUNWithheld)
	}
}

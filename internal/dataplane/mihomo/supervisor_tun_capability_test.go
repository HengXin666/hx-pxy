package mihomo

import (
	"context"
	"os"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

// #51 R5: after an AppImage update the Mihomo binary has lost its setcap
// CAP_NET_ADMIN while the stored TUN switch is still on. Apply must still
// bring the data plane up without the TUN and say why; once the capability
// is back (the user re-ran setcap) a supervisor tick applies again to bring
// the TUN back. Without root the real TUN still cannot come up, so the test
// asserts the re-apply decision (one more compile), not a running TUN.
func TestSupervisorWithholdsTUNWithoutCapabilityAndReappliesOnceGranted(t *testing.T) {
	manager, _, _ := newSupervisedManager(t, reservePort(t))
	reads := 0
	manager.compiler.SetClientSource(countingClientSource{reads: &reads, document: clientprofile.Document{
		Config: map[string]any{"rules": []any{"MATCH,DIRECT"}},
		Mode:   clientprofile.ModeRule,
		TUN:    true,
		Ports:  clientprofile.Ports{Mixed: reservePort(t)},
	}})
	manager.compiler.foreignTUNs = func() []string { return nil }
	capable := false
	manager.compiler.tunCapable = func() bool { return capable }
	ctx := context.Background()
	if err := manager.Apply(ctx); err != nil {
		t.Fatalf("Apply() with TUN on and no CAP_NET_ADMIN = %v", err)
	}
	status := manager.Status()
	if status.State != "running" || status.TUNWithheld != clientprofile.TUNReasonNoCapability {
		t.Fatalf("status = %+v, want running with tun_withheld no_capability", status)
	}
	active, err := os.ReadFile(manager.activePath)
	if err != nil {
		t.Fatal(err)
	}
	if tun, _ := decodeDocument(t, active)["tun"].(map[string]any); tun["enable"] != false {
		t.Fatalf("active tun = %v, want disabled", tun)
	}

	applied := reads
	manager.superviseOnce(ctx)
	if reads != applied {
		t.Fatalf("supervisor compiled again while Mihomo still lacks CAP_NET_ADMIN")
	}

	capable = true
	manager.superviseOnce(ctx)
	if reads != applied+1 {
		t.Fatalf("compiles after the capability came back = %d, want one Apply to bring the TUN back", reads-applied)
	}
	// The fake grants a capability the binary does not hold, so this Apply
	// times out on the TUN and rolls back; the data plane keeps serving.
	if status := manager.Status(); !status.Running {
		t.Fatalf("status after the TUN restore attempt = %+v, want the rolled back data plane serving", status)
	}
}

// #51 R4: the client TUN is up and Clash Verge's Mihomo starts its own TUN
// later; its ip rule 9000 precedes ours (9100) and takes all host traffic.
// A supervisor tick must apply again so the document withholds our TUN with
// foreign_tun, leave it withheld while the foreign TUN stays (no loop), and
// bring it back once that TUN goes away. Without root the real TUN cannot
// come up, so the test marks the accepted document as running the client TUN
// by hand and asserts on compile counts and the accepted document.
func TestSupervisorWithholdsRunningTUNWhenAForeignTUNComesUp(t *testing.T) {
	manager, _, _ := newSupervisedManager(t, reservePort(t))
	reads := 0
	document := clientprofile.Document{
		Config: map[string]any{"rules": []any{"MATCH,DIRECT"}},
		Mode:   clientprofile.ModeRule,
		Ports:  clientprofile.Ports{Mixed: reservePort(t)},
	}
	manager.compiler.SetClientSource(countingClientSource{reads: &reads, document: document})
	var foreign []string
	manager.compiler.foreignTUNs = func() []string { return foreign }
	manager.compiler.tunCapable = func() bool { return true }
	ctx := context.Background()
	if err := manager.Apply(ctx); err != nil {
		t.Fatalf("Apply() = %v", err)
	}
	// Stand in for an accepted document whose client TUN is up: the TUN-on
	// compile becomes the accepted one without Mihomo bringing the TUN up.
	document.TUN = true
	manager.compiler.SetClientSource(countingClientSource{reads: &reads, document: document})
	running, err := manager.compiler.Compile(ctx)
	if err != nil || !running.ClientTUN || running.TUNDevice != managedTUNDevice {
		t.Fatalf("Compile() with TUN on = client TUN %v device %q, %v", running.ClientTUN, running.TUNDevice, err)
	}
	manager.mu.Lock()
	manager.lastCompiled = running
	manager.mu.Unlock()

	applied := reads
	manager.superviseOnce(ctx)
	if reads != applied {
		t.Fatalf("supervisor compiled again with no foreign TUN up")
	}

	foreign = []string{"Meta"}
	manager.superviseOnce(ctx)
	if reads != applied+1 {
		t.Fatalf("compiles after the foreign TUN came up = %d, want one Apply to withhold ours", reads-applied)
	}
	status := manager.Status()
	if !status.Running || status.TUNWithheld != clientprofile.TUNReasonForeignTUN {
		t.Fatalf("status = %+v, want running with tun_withheld foreign_tun", status)
	}
	manager.mu.Lock()
	accepted := manager.lastCompiled
	manager.mu.Unlock()
	if accepted.ClientTUN || accepted.TUNDevice != "" {
		t.Fatalf("accepted document runs the TUN (client %v, device %q), want it withheld", accepted.ClientTUN, accepted.TUNDevice)
	}
	if tun, _ := decodeDocument(t, accepted.YAML)["tun"].(map[string]any); tun["enable"] != false {
		t.Fatalf("accepted tun = %v, want disabled", tun)
	}

	applied = reads
	for range 3 {
		manager.superviseOnce(ctx)
	}
	if reads != applied {
		t.Fatalf("supervisor compiled %d more times while the foreign TUN stays up, want none", reads-applied)
	}

	foreign = nil
	manager.superviseOnce(ctx)
	if reads != applied+1 {
		t.Fatalf("compiles after the foreign TUN went = %d, want one Apply to bring the TUN back", reads-applied)
	}
	// That Apply times out on the TUN without root and rolls back; the
	// document it compiled carries the TUN again.
	compiled, err := manager.compiler.Compile(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !compiled.ClientTUN || compiled.TUNWithheld != "" {
		t.Fatalf("compiled after the foreign TUN went: client TUN %v withheld %q, want the TUN back", compiled.ClientTUN, compiled.TUNWithheld)
	}
	if tun, _ := decodeDocument(t, compiled.YAML)["tun"].(map[string]any); tun["enable"] != true {
		t.Fatalf("compiled tun = %v, want enabled", tun)
	}
}

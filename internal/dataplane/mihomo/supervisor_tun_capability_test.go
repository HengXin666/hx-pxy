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

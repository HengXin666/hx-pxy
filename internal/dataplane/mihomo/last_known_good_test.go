package mihomo

import (
	"context"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
)

// servingReports records what a Manager's serving hook reported.
type servingReports struct {
	mu   sync.Mutex
	seen []bool
}

func (r *servingReports) hook(serving bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.seen = append(r.seen, serving)
}

func (r *servingReports) list() []bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]bool(nil), r.seen...)
}

// stopLeavingConfig stops manager's Mihomo and keeps active.yaml, the state a
// crash, a reboot or a tray 退出 leaves for the next hx-pxyd.
func stopLeavingConfig(t *testing.T, manager *Manager) {
	t.Helper()
	manager.mu.Lock()
	defer manager.mu.Unlock()
	if err := manager.stopLocked(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !fileExists(manager.activePath) {
		t.Fatal("active.yaml is gone after stopping Mihomo")
	}
}

// R7: the daemon starts, the desired state no longer compiles and no Mihomo
// runs. The data plane comes up on the active.yaml the last run accepted,
// the Apply error is still returned and readable, the supervisor keeps it up
// when it dies, and once the cause is fixed a supervisor tick replaces it.
func TestManagerServesLastKnownGoodWhenStartupApplyFails(t *testing.T) {
	fixture := newAdoptFixture(t)
	first, _ := fixture.applied(t)
	stopLeavingConfig(t, first)

	reports := &servingReports{}
	manager := fixture.manager(t, WithServingHook(reports.hook))
	fixture.compiler.SetClientSource(failingClientSource{})
	ctx := context.Background()
	err := manager.Apply(ctx)
	if err == nil {
		t.Fatal("Apply() with a desired state that does not compile succeeded")
	}
	status := manager.Status()
	if !status.Running || status.State != "running" || status.Degraded != degradedLastKnownGood || status.PID <= 0 {
		t.Fatalf("status after the failed Apply = %+v, want running on the last known good config", status)
	}
	if status.LastError != err.Error() || !strings.Contains(status.LastError, "unreadable") {
		t.Fatalf("LastError = %q, want the Apply error %q", status.LastError, err)
	}
	if status.ListenerCount != 1 || status.ActiveListeners[0].Port != fixture.port {
		t.Fatalf("listeners = %+v, want the old port %d", status.ActiveListeners, fixture.port)
	}
	waitForwarding(t, fixture.port, "", "")
	fixture.dial(t).echoes(t, "last known good")
	t.Cleanup(func() { _ = syscall.Kill(status.PID, syscall.SIGKILL) })

	// It dies while the desired state still fails: the supervisor brings it back.
	manager.mu.Lock()
	item := manager.process
	manager.mu.Unlock()
	if err := syscall.Kill(item.pid, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	<-item.done
	manager.superviseOnce(ctx)
	restarted := manager.Status()
	if !restarted.Running || restarted.Degraded != degradedLastKnownGood || restarted.PID == status.PID {
		t.Fatalf("status after the degraded Mihomo died = %+v, want it restarted from the file", restarted)
	}
	if restarted.LastError != err.Error() {
		t.Fatalf("LastError after the restart = %q, want the Apply error kept", restarted.LastError)
	}
	t.Cleanup(func() { _ = syscall.Kill(restarted.PID, syscall.SIGKILL) })
	waitForwarding(t, fixture.port, "", "")
	fixture.dial(t).echoes(t, "restarted")

	fixture.compiler.SetClientSource(nil)
	manager.superviseOnce(ctx)
	fixed := manager.Status()
	if !fixed.Running || fixed.State != "running" || fixed.Degraded != "" || fixed.LastError != "" {
		t.Fatalf("status after the cause was fixed = %+v, want running on the applied config", fixed)
	}
	manager.mu.Lock()
	accepted := manager.lastCompiled.YAML != nil
	manager.mu.Unlock()
	if !accepted {
		t.Fatal("the supervisor's Apply did not record an accepted configuration")
	}
	fixture.dial(t).echoes(t, "applied")
	if seen := reports.list(); len(seen) != 0 {
		t.Fatalf("serving hook reports = %v, want none: the data plane never stopped serving", seen)
	}
}

// R7: with no active.yaml to fall back to there is no data plane; the hook
// says so (the client layer restores the desktop proxy), and says serving
// again once an Apply succeeds.
func TestManagerReportsNoDataPlaneWithoutLastKnownGood(t *testing.T) {
	fixture := newAdoptFixture(t)
	reports := &servingReports{}
	manager := fixture.manager(t, WithServingHook(reports.hook))
	fixture.compiler.SetClientSource(failingClientSource{})
	ctx := context.Background()
	if err := manager.Apply(ctx); err == nil {
		t.Fatal("Apply() with a desired state that does not compile succeeded")
	}
	if status := manager.Status(); status.Running || status.Degraded != "" || status.State != "failed" {
		t.Fatalf("status without a last known good config = %+v, want failed and not running", status)
	}
	if seen := reports.list(); !slices.Equal(seen, []bool{false}) {
		t.Fatalf("serving hook reports = %v, want [false]", seen)
	}

	fixture.compiler.SetClientSource(nil)
	if err := manager.Apply(ctx); err != nil {
		t.Fatalf("Apply() after the fix = %v", err)
	}
	if seen := reports.list(); !slices.Equal(seen, []bool{false, true}) {
		t.Fatalf("serving hook reports = %v, want [false true]", seen)
	}
}

// The top-level client ports count as endpoints of the fallback document.
func TestReadActiveDocumentIncludesTopLevelPorts(t *testing.T) {
	path := t.TempDir() + "/active.yaml"
	content := "mixed-port: 7890\nsocks-port: 7891\nallow-lan: true\nlisteners:\n  - {name: a, type: mixed, listen: 127.0.0.1, port: 30001}\nproxies:\n  - {name: p, type: direct}\n"
	if err := writeFileAtomic(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	endpoints, proxies, err := readActiveDocument(path, true)
	if err != nil {
		t.Fatal(err)
	}
	want := []Endpoint{{BindAddress: "127.0.0.1", Port: 30001},
		{ID: "client-mixed", Name: "client mixed", Kind: "mixed", BindAddress: "0.0.0.0", Port: 7890},
		{ID: "client-socks", Name: "client socks", Kind: "socks", BindAddress: "0.0.0.0", Port: 7891}}
	if !slices.Equal(endpoints, want) || proxies != 1 {
		t.Fatalf("endpoints = %+v, proxies = %d; want %+v, 1", endpoints, proxies, want)
	}
}

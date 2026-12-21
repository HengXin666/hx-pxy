package mihomo

import (
	"context"
	"os"
	"testing"
	"time"
)

// Issue #93: every Mihomo started from a data directory keeps an owner across
// hx-pxyd restarts. These tests run on the fake Mihomo (fake_mihomo_test.go).

// A Mihomo with the setcap TUN capability is not dumpable, so its
// /proc/<pid>/exe is unreadable. The next hx-pxyd must still adopt it; before
// #93 it discarded the record, started a second Mihomo and left this one
// running with nobody to stop it.
func TestNonDumpableMihomoIsAdoptedNotOrphaned(t *testing.T) {
	data := newFakeDataDir(t, "v1")
	pid := data.startMihomo(t, true, 0)
	data.writeRecord(t, pid, "v1")

	manager := data.manager(t)
	if status := manager.Status(); !status.Adopted || status.PID != pid || !status.Running || status.PendingRestart != "" {
		t.Fatalf("status = %+v, want non-dumpable pid %d adopted", status, pid)
	}
	if _, err := os.Stat(manager.recordPath()); err != nil {
		t.Fatalf("record after adopting: %v", err)
	}
	closeStoppingDataPlane(t, manager)
	waitGone(t, pid)
}

// An hx-pxyd that exits mid-drain hands the drain to the next one with the
// time already waited: repeated restarts must not reset the deadline.
func TestRestartDuringDrainKeepsTheDrainDeadline(t *testing.T) {
	data := newFakeDataDir(t, "v2")
	pid := data.startMihomo(t, false, 1)
	data.writeRecord(t, pid, "v1")

	first := data.manager(t, WithDrainTimeout(time.Hour))
	if status := first.Status(); status.PID != pid || status.PendingRestart != restartBinaryUpdated {
		t.Fatalf("status = %+v, want pid %d draining", status, pid)
	}
	detach(t, first)
	time.Sleep(100 * time.Millisecond)

	second := data.manager(t, WithDrainTimeout(50*time.Millisecond))
	if status := second.Status(); status.PID != pid || status.PendingRestart != restartBinaryUpdated {
		t.Fatalf("status = %+v, want pid %d still draining", status, pid)
	}
	second.mu.Lock()
	drained := second.drainedLocked(context.Background())
	second.mu.Unlock()
	if !drained {
		t.Fatal("drain restarted from zero after the hx-pxyd restart; want the deadline counted from the first adoption")
	}
}

// A second Mihomo serving the same runtime directory (started while the first
// was not adopted) is owned too: the stop-on-exit Close stops both.
func TestStrayMihomoServingTheDataDirIsStoppedWithTheDataPlane(t *testing.T) {
	data := newFakeDataDir(t, "v1")
	stray := data.startMihomo(t, true, 0)
	active := data.startMihomo(t, true, 0)
	data.writeRecord(t, active, "v1")

	manager := data.manager(t, WithDrainTimeout(time.Hour))
	if status := manager.Status(); status.PID != active || !status.Adopted {
		t.Fatalf("status = %+v, want pid %d adopted", status, active)
	}
	if !processAlive(stray) {
		t.Fatalf("stray Mihomo %d stopped before its drain deadline", stray)
	}
	closeStoppingDataPlane(t, manager)
	waitGone(t, active)
	waitGone(t, stray)
}

// A draining Mihomo recorded by an hx-pxyd that exited is re-owned by the
// next one with the recorded deadline, and stopped once that deadline passed.
func TestRecordedDrainingMihomoIsStoppedAfterARestartPastItsDeadline(t *testing.T) {
	data := newFakeDataDir(t, "v1")
	stray := data.startMihomo(t, false, 1)
	active := data.startMihomo(t, false, 0)
	data.writeRecord(t, active, "v1")

	first := data.manager(t, WithDrainTimeout(300*time.Millisecond))
	if !processAlive(stray) {
		t.Fatalf("stray Mihomo %d stopped before its drain deadline", stray)
	}
	detach(t, first)
	time.Sleep(400 * time.Millisecond)

	second := data.manager(t, WithDrainTimeout(time.Hour))
	second.superviseOnce(context.Background())
	waitGone(t, stray)
	if status := second.Status(); status.PID != active || !processAlive(active) {
		t.Fatalf("status = %+v, want pid %d still serving", status, active)
	}
}

// Starting a Mihomo while another one is still the Manager's never forgets
// the old one: it becomes a draining process the Manager still stops.
func TestStartingOverAnAdoptedMihomoKeepsItOwned(t *testing.T) {
	data := newFakeDataDir(t, "v1")
	old := data.startMihomo(t, false, 0)
	data.writeRecord(t, old, "v1")
	manager := data.manager(t, WithDrainTimeout(time.Hour))

	manager.mu.Lock()
	err := manager.startLocked(data.active)
	fresh := manager.status.PID
	manager.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if fresh == old || fresh <= 0 {
		t.Fatalf("pid after start = %d, want a new Mihomo besides %d", fresh, old)
	}
	closeStoppingDataPlane(t, manager)
	waitGone(t, fresh)
	waitGone(t, old)
}

package mihomo

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A caller that gives up while Apply stops Mihomo (the GUI's 15 s timeout
// cancelling the request, 2026-12-28 incident: "Mihomo stop timed out;
// sending SIGKILL" reason=context) must not abort the stop half way: Mihomo
// gets its graceful exit and Apply finishes.
func TestApplyFinishesWhenTheCallerGivesUpDuringStop(t *testing.T) {
	data := newFakeDataDir(t, "v1")
	marker := filepath.Join(t.TempDir(), "sigterm")
	t.Setenv(fakeMihomoSlowExitEnv, marker)
	pid := data.startMihomo(t, false, 0)
	data.writeRecord(t, pid, "v1")
	manager := data.manager(t)
	if status := manager.Status(); status.PID != pid {
		t.Fatalf("status = %+v, want pid %d adopted", status, pid)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
			if _, err := os.Stat(marker); err == nil {
				cancel()
				return
			}
		}
	}()
	if err := manager.Apply(ctx); err != nil {
		t.Fatalf("Apply whose caller gave up during the stop = %v, want it finished", err)
	}
	if status := manager.Status(); status.State != "idle" || status.Running {
		t.Fatalf("status = %+v, want idle (the empty document stops the data plane)", status)
	}
}

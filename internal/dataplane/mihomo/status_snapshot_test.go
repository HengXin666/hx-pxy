package mihomo

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	listenerservice "github.com/HengXin666/hx-pxy/internal/listener"
	"github.com/HengXin666/hx-pxy/internal/proxygroup"
	"github.com/HengXin666/hx-pxy/internal/secret"
	"github.com/HengXin666/hx-pxy/internal/store"
)

// blockingFixture is a Manager whose binary is a script: `-t` blocks in a
// sleep once the block file exists (after touching the entered file), every
// other call goes to real (the real Mihomo, or a stand-in).
type blockingFixture struct {
	manager   *Manager
	block     string
	entered   string
	listeners *listenerservice.Service
	groupID   string
}

func newBlockingFixture(t *testing.T, real string) *blockingFixture {
	t.Helper()
	ctx := context.Background()
	directory := t.TempDir()
	fixture := &blockingFixture{
		block:   filepath.Join(directory, "block"),
		entered: filepath.Join(directory, "entered"),
	}
	script := filepath.Join(directory, "mihomo-wrapper")
	body := "#!/bin/sh\nfor a in \"$@\"; do\n" +
		"  if [ \"$a\" = \"-t\" ] && [ -e '" + fixture.block + "' ]; then touch '" + fixture.entered + "'; exec sleep 10; fi\n" +
		"done\nexec " + real + " \"$@\"\n"
	if err := os.WriteFile(script, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	database, err := store.Open(ctx, filepath.Join(directory, "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	box, err := secret.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	compiler, err := NewCompiler(database, box)
	if err != nil {
		t.Fatal(err)
	}
	manager, err := NewManager(compiler, script, filepath.Join(directory, "runtime", "active.yaml"),
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		closeStoppingDataPlane(t, manager)
		_ = database.Close()
	})
	groups, err := proxygroup.NewService(database, deferredApply{})
	if err != nil {
		t.Fatal(err)
	}
	listeners, err := listenerservice.NewService(database, box, deferredApply{})
	if err != nil {
		t.Fatal(err)
	}
	group, err := groups.Create(ctx, proxygroup.CreateRequest{
		Name: "snapshot", Strategy: "manual", SourceSpec: proxygroup.SourceSpec{IncludeDirect: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	fixture.manager, fixture.listeners, fixture.groupID = manager, listeners, group.ID
	return fixture
}

func (f *blockingFixture) addListener(t *testing.T, name string) {
	t.Helper()
	if _, err := f.listeners.Create(context.Background(), listenerservice.CreateRequest{
		Name: name, Kind: "mixed", BindAddress: "127.0.0.1", Port: reservePort(t), ProxyGroupID: f.groupID,
	}); err != nil {
		t.Fatal(err)
	}
}

// applyBlocked starts an Apply that blocks in `mihomo -t` until ctx ends and
// returns once it is there; the channel yields Apply's result.
func (f *blockingFixture) applyBlocked(t *testing.T, ctx context.Context) <-chan error {
	t.Helper()
	if err := os.WriteFile(f.block, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- f.manager.Apply(ctx) }()
	deadline := time.Now().Add(5 * time.Second)
	for !fileExists(f.entered) {
		if time.Now().After(deadline) {
			t.Fatal("Apply never reached validation")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if f.manager.mu.TryLock() {
		f.manager.mu.Unlock()
		t.Fatal("Apply is in validation but m.mu is free; the test proves nothing")
	}
	return done
}

// within runs call and fails when it takes longer than bound.
func within(t *testing.T, name string, bound time.Duration, call func()) {
	t.Helper()
	start := time.Now()
	finished := make(chan struct{})
	go func() {
		call()
		close(finished)
	}()
	select {
	case <-finished:
	case <-time.After(bound):
		t.Fatalf("%s blocked behind Apply for more than %v", name, bound)
	}
	t.Logf("%s returned in %v while Apply held m.mu", name, time.Since(start))
}

func waitApply(t *testing.T, done <-chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(10 * time.Second):
		t.Fatal("Apply did not honour its context in validation")
		return nil
	}
}

// R15: Status and the UI reads answer at once while Apply sits in `mihomo
// -t`, showing the state before it. No real Mihomo needed: `true` stands in
// for every call but the blocked validation.
func TestUIReadsDoNotWaitForApplyInValidation(t *testing.T) {
	if _, err := exec.LookPath("sleep"); err != nil {
		t.Skip("sleep is not available")
	}
	fixture := newBlockingFixture(t, "true")
	fixture.addListener(t, "blocked")
	before := fixture.manager.Status()

	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	done := fixture.applyBlocked(t, ctx)

	var during Status
	within(t, "Status", 100*time.Millisecond, func() { during = fixture.manager.Status() })
	if during.State != before.State || during.Running || during.LastError != "" {
		t.Fatalf("Status during Apply = %+v, want the state before it %+v", during, before)
	}
	within(t, "ClientStatus", 100*time.Millisecond, func() { _ = fixture.manager.ClientStatus() })
	within(t, "TUNAvailability", 100*time.Millisecond, func() { _ = fixture.manager.TUNAvailability(context.Background()) })
	within(t, "ClientGroups", 100*time.Millisecond, func() {
		if _, err := fixture.manager.ClientGroups(context.Background()); !errors.Is(err, ErrNotRunning) {
			t.Errorf("ClientGroups with nothing running = %v, want ErrNotRunning", err)
		}
	})

	if err := waitApply(t, done); err == nil {
		t.Fatal("Apply whose validation outlived its context succeeded")
	}
	after := fixture.manager.Status()
	if after.State != "failed" || after.LastError == "" {
		t.Fatalf("Status after the failed Apply = %+v, want the failure published", after)
	}
}

// R15 with a real data plane: while a second Apply validates, Status still
// shows the serving Mihomo and the controller reads reach it.
func TestRunningDataPlaneStaysReadableDuringApply(t *testing.T) {
	real, err := exec.LookPath("mihomo")
	if err != nil {
		t.Skip("mihomo is not available")
	}
	fixture := newBlockingFixture(t, real)
	fixture.addListener(t, "first")
	if err := fixture.manager.Apply(context.Background()); err != nil {
		t.Fatalf("first Apply() = %v", err)
	}
	before := fixture.manager.Status()
	if !before.Running || before.PID == 0 || before.ListenerCount != 1 {
		t.Fatalf("status after the first Apply = %+v, want running with one listener", before)
	}

	fixture.addListener(t, "second")
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	done := fixture.applyBlocked(t, ctx)

	var during Status
	within(t, "Status", 100*time.Millisecond, func() { during = fixture.manager.Status() })
	if !during.Running || during.PID != before.PID || during.ListenerCount != 1 || during.State != "running" {
		t.Fatalf("Status during Apply = %+v, want the running state before it", during)
	}
	within(t, "TrafficSnapshot", 2*time.Second, func() {
		if _, err := fixture.manager.TrafficSnapshot(context.Background()); err != nil {
			t.Errorf("TrafficSnapshot during Apply = %v", err)
		}
	})
	within(t, "ClientStatus", 100*time.Millisecond, func() {
		if status := fixture.manager.ClientStatus(); !status.Running {
			t.Errorf("ClientStatus during Apply = %+v, want running", status)
		}
	})

	if err := waitApply(t, done); err == nil {
		t.Fatal("Apply whose validation outlived its context succeeded")
	}
	after := fixture.manager.Status()
	if !after.Running || after.PID != before.PID || after.ListenerCount != 1 || after.LastError == "" {
		t.Fatalf("Status after the failed Apply = %+v, want the old Mihomo kept and the failure named", after)
	}
}

package portforward

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func newTestService(t *testing.T, units *Units) *Service {
	t.Helper()
	service, err := NewService(openStore(t), WithSSHCommand(os.Args[0]), WithBackoff(fastBackoff),
		WithUnits(units), WithAdoptTimeout(5*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	return service
}

func TestInputNormalize(t *testing.T) {
	valid := Input{Target: "loli@192.0.2.10", LocalPort: 18787, RemotePort: 8787}
	normalized, err := valid.normalize()
	if err != nil {
		t.Fatal(err)
	}
	if normalized.LocalHost != "127.0.0.1" || normalized.RemoteHost != "127.0.0.1" || normalized.Name != "192.0.2.10:8787" {
		t.Fatalf("defaults = %+v", normalized)
	}
	bad := []Input{
		{Target: "-oProxyCommand=x", LocalPort: 1, RemotePort: 1},
		{Target: "a b", LocalPort: 1, RemotePort: 1},
		{Target: "host:99999", LocalPort: 1, RemotePort: 1},
		{Target: "host", LocalHost: "0.0.0.0", LocalPort: 1, RemotePort: 1},
		{Target: "host", LocalPort: 0, RemotePort: 1},
		{Target: "host", LocalPort: 1, RemotePort: 70000},
		{Target: "host", Identity: "relative/key", LocalPort: 1, RemotePort: 1},
		{Target: "host", RemoteHost: "-x", LocalPort: 1, RemotePort: 1},
	}
	for _, input := range bad {
		if _, err := input.normalize(); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v: err = %v, want ErrInvalid", input, err)
		}
	}
	for raw, want := range map[string]string{
		"example.com": "example.com", "u@example.com:2222": "u@example.com:2222", "u@[::1]:22": "u@[::1]:22", "dev-vm": "dev-vm",
	} {
		parsed, err := parseTarget(raw)
		if err != nil || parsed.String() != want {
			t.Errorf("parseTarget(%q) = %v, %v", raw, parsed, err)
		}
	}
}

func TestServiceCRUDDrivesSupervisor(t *testing.T) {
	useFakeSSH(t, "listen")
	service := newTestService(t, nil)
	runService(t, service)
	ctx := context.Background()
	subscription, err := service.Subscribe()
	if err != nil {
		t.Fatal(err)
	}
	defer subscription.Close()
	port := freePort(t)

	created, err := service.Create(ctx, Input{Name: "dev", Target: "loli@192.0.2.10", LocalPort: port, RemotePort: 8787})
	if err != nil {
		t.Fatal(err)
	}
	if !created.Enabled || created.LocalAddress != "127.0.0.1:"+strconv.Itoa(port) {
		t.Fatalf("created = %+v", created)
	}
	eventually(t, "running", func() bool {
		view, _ := service.Get(ctx, created.ID)
		return view.Status.State == StateRunning
	})
	select {
	case <-subscription.C:
	default:
		t.Fatal("no change signal")
	}
	if _, err := service.Create(ctx, Input{Target: "example.com", LocalPort: port, RemotePort: 1}); !errors.Is(err, ErrPortTaken) {
		t.Fatalf("duplicate local address: err = %v", err)
	}

	disabled := false
	updated, err := service.Update(ctx, created.ID, Input{Name: "dev", Target: "loli@192.0.2.10", LocalPort: port, RemotePort: 8787, Enabled: &disabled})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Enabled || updated.Status.State != StateStopped {
		t.Fatalf("updated = %+v", updated)
	}
	eventually(t, "port freed", func() bool { return !dialable(updated.LocalAddress) })
	if _, err := service.Restart(ctx, created.ID); !errors.Is(err, ErrInvalid) {
		t.Fatalf("restart disabled: err = %v", err)
	}
	if err := service.Delete(ctx, created.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Get(ctx, created.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("get deleted: err = %v", err)
	}
	if err := service.Delete(ctx, created.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete twice: err = %v", err)
	}
}

func adoptFixture(t *testing.T) (*Service, *fakeSystemctl, string, int) {
	t.Helper()
	dir := t.TempDir()
	port := freePort(t)
	unit := "vm-fwd-" + strconv.Itoa(port) + ".service"
	content := fmt.Sprintf("[Service]\nExecStart=/usr/bin/ssh -N -o BatchMode=yes -L 127.0.0.1:%d:127.0.0.1:8787 loli@192.0.2.10\nRestart=always\n", port)
	if err := os.WriteFile(filepath.Join(dir, unit), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	systemctl := newFakeSystemctl()
	systemctl.addUnit(t, unit, "127.0.0.1:"+strconv.Itoa(port))
	service := newTestService(t, &Units{Dir: dir, Systemctl: systemctl.run})
	runService(t, service)
	return service, systemctl, unit, port
}

func TestAdoptStopsUnitThenRunsForwardThenDisablesUnit(t *testing.T) {
	useFakeSSH(t, "listen")
	service, systemctl, unit, port := adoptFixture(t)
	ctx := context.Background()

	candidates, err := service.ScanSystemd(ctx)
	if err != nil || len(candidates) != 1 || !candidates[0].Supported || !candidates[0].Active {
		t.Fatalf("candidates = %+v, %v", candidates, err)
	}
	results, err := service.AdoptSystemd(ctx, []string{unit})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || !results[0].OK || results[0].ForwardID == "" {
		t.Fatalf("results = %+v", results)
	}
	view, err := service.Get(ctx, results[0].ForwardID)
	if err != nil || view.Status.State != StateRunning || view.AdoptedUnit != unit || view.LocalPort != port {
		t.Fatalf("adopted forward = %+v, %v", view, err)
	}
	if active, enabled := systemctl.state(unit); active || enabled {
		t.Fatalf("unit after adoption: active=%v enabled=%v", active, enabled)
	}
	if left, _ := service.ScanSystemd(ctx); len(left) != 0 {
		t.Fatalf("adopted unit still offered: %+v", left)
	}
	again, _ := service.AdoptSystemd(ctx, []string{unit})
	if again[0].OK {
		t.Fatal("unit adopted twice")
	}

	// Release hands the port back and removes the forward.
	if err := service.ReleaseSystemd(ctx, view.ID); err != nil {
		t.Fatal(err)
	}
	if active, enabled := systemctl.state(unit); !active || !enabled {
		t.Fatalf("unit after release: active=%v enabled=%v", active, enabled)
	}
	if _, err := service.Get(ctx, view.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("forward after release: %v", err)
	}
}

func TestAdoptRollsBackWhenSSHFails(t *testing.T) {
	useFakeSSH(t, "fail")
	service, systemctl, unit, port := adoptFixture(t)
	ctx := context.Background()

	results, err := service.AdoptSystemd(ctx, []string{unit})
	if err != nil {
		t.Fatal(err)
	}
	if results[0].OK || !results[0].RolledBack || results[0].Error == "" {
		t.Fatalf("results = %+v", results)
	}
	if active, enabled := systemctl.state(unit); !active || !enabled {
		t.Fatalf("unit after rollback: active=%v enabled=%v", active, enabled)
	}
	if !dialable("127.0.0.1:" + strconv.Itoa(port)) {
		t.Fatal("port not served by the unit after rollback")
	}
	if forwards, _ := service.List(ctx); len(forwards) != 0 {
		t.Fatalf("forward left behind: %+v", forwards)
	}
}

func TestAdoptRollsBackWhenDisableFails(t *testing.T) {
	useFakeSSH(t, "listen")
	service, systemctl, unit, _ := adoptFixture(t)
	systemctl.fail["disable "+unit] = true

	results, _ := service.AdoptSystemd(context.Background(), []string{unit})
	if results[0].OK || !results[0].RolledBack {
		t.Fatalf("results = %+v", results)
	}
	if active, _ := systemctl.state(unit); !active {
		t.Fatal("unit not restarted after rollback")
	}
	if forwards, _ := service.List(context.Background()); len(forwards) != 0 {
		t.Fatalf("forward left behind: %+v", forwards)
	}
}

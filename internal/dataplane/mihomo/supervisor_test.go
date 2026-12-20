package mihomo

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	listenerservice "github.com/HengXin666/hx-pxy/internal/listener"
	"github.com/HengXin666/hx-pxy/internal/proxygroup"
	"github.com/HengXin666/hx-pxy/internal/secret"
	"github.com/HengXin666/hx-pxy/internal/store"
)

// deferredApply stores desired state without applying it, so a test decides
// when the Manager's first Apply runs.
type deferredApply struct{}

func (deferredApply) Apply(context.Context) error { return nil }

// newSupervisedManager returns a Manager with one mixed listener on port and
// the name of the group it routes through; nothing is applied yet.
func newSupervisedManager(t *testing.T, port int) (*Manager, string) {
	t.Helper()
	binary, err := exec.LookPath("mihomo")
	if err != nil {
		t.Skip("mihomo is not available")
	}
	ctx := context.Background()
	directory := t.TempDir()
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
	manager, err := NewManager(compiler, binary, filepath.Join(directory, "runtime", "active.yaml"),
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		closeContext, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := manager.Close(closeContext); err != nil {
			t.Errorf("Close() error = %v", err)
		}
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
		Name: "supervised", Strategy: "manual", SourceSpec: proxygroup.SourceSpec{IncludeDirect: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := listeners.Create(ctx, listenerservice.CreateRequest{
		Name: "supervised-mixed", Kind: "mixed", BindAddress: "127.0.0.1", Port: port, ProxyGroupID: group.ID,
	}); err != nil {
		t.Fatal(err)
	}
	return manager, group.Name
}

// The daemon started while another proxy client held a listener port: the
// first Apply failed. Once the port is free, one supervisor tick must bring
// the data plane up and report it running, so controller calls work.
func TestSupervisorAppliesOnceABusyPortIsFreed(t *testing.T) {
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := occupied.Addr().(*net.TCPAddr).Port
	manager, groupName := newSupervisedManager(t, port)
	ctx := context.Background()

	if err := manager.Apply(ctx); err == nil {
		t.Fatal("Apply() succeeded while the listener port was taken")
	}
	if status := manager.Status(); status.Running || status.State != "failed" {
		t.Fatalf("status after failed Apply = %+v", status)
	}
	if err := occupied.Close(); err != nil {
		t.Fatal(err)
	}

	manager.superviseOnce(ctx)

	status := manager.Status()
	if !status.Running || status.State != "running" || status.LastError != "" || status.ListenerCount != 1 {
		t.Fatalf("status after one supervisor tick = %+v, want running with the listener", status)
	}
	if _, err := manager.ReadGroup(ctx, groupName); err != nil {
		t.Fatalf("ReadGroup() after recovery = %v", err)
	}
	if _, err := manager.TrafficSnapshot(ctx); err != nil {
		t.Fatalf("TrafficSnapshot() after recovery = %v", err)
	}
	if !portListening(port) {
		t.Fatalf("listener port %d is not served after recovery", port)
	}
}

// While the port stays taken the supervisor keeps retrying within the
// circuit breaker and then stops, keeping the cause readable.
func TestSupervisorApplyRetriesStopAtTheBreaker(t *testing.T) {
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer occupied.Close()
	port := occupied.Addr().(*net.TCPAddr).Port
	manager, _ := newSupervisedManager(t, port)
	done := make(chan struct{})
	close(done)
	manager.sup = &supervisor{cancel: func() {}, supervisorDone: supervisorDone{done: done}}
	ctx := context.Background()
	if err := manager.Apply(ctx); err == nil {
		t.Fatal("Apply() succeeded while the listener port was taken")
	}
	for range supervisorMaxRestarts + 2 {
		manager.superviseOnce(ctx)
	}
	if attempts := len(manager.sup.restarts); attempts != supervisorMaxRestarts {
		t.Fatalf("Apply retries = %d, want %d", attempts, supervisorMaxRestarts)
	}
	status := manager.Status()
	if status.Running {
		t.Fatalf("status = %+v, want not running", status)
	}
	want := "127.0.0.1:" + strconv.Itoa(port)
	if !strings.Contains(status.LastError, supervisorTrippedPrefix) || !strings.Contains(status.LastError, want) {
		t.Fatalf("LastError = %q, want the breaker and the busy port", status.LastError)
	}
}

// A Mihomo that died and was restarted by the supervisor is reported
// running again, so controller calls stop failing with ErrNotRunning.
func TestSupervisorReportsRestartedMihomoRunning(t *testing.T) {
	manager, groupName := newSupervisedManager(t, reservePort(t))
	ctx := context.Background()
	if err := manager.Apply(ctx); err != nil {
		t.Fatalf("Apply() = %v", err)
	}
	manager.mu.Lock()
	item := manager.process
	manager.mu.Unlock()
	if err := item.command.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	<-item.done
	if _, err := manager.ReadGroup(ctx, groupName); !errors.Is(err, ErrNotRunning) {
		t.Fatalf("ReadGroup() with Mihomo dead = %v, want ErrNotRunning", err)
	}

	manager.superviseOnce(ctx)

	if status := manager.Status(); !status.Running || status.State != "running" || status.LastError != "" {
		t.Fatalf("status after supervisor restart = %+v, want running", status)
	}
	if _, err := manager.ReadGroup(ctx, groupName); err != nil {
		t.Fatalf("ReadGroup() after supervisor restart = %v", err)
	}
}

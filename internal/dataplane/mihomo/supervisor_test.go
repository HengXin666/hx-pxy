package mihomo

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
	listenerservice "github.com/HengXin666/hx-pxy/internal/listener"
	"github.com/HengXin666/hx-pxy/internal/proxygroup"
	"github.com/HengXin666/hx-pxy/internal/secret"
	"github.com/HengXin666/hx-pxy/internal/store"
)

// deferredApply stores desired state without applying it, so a test decides
// when the Manager's first Apply runs.
type deferredApply struct{}

func (deferredApply) Apply(context.Context) error { return nil }

// newSupervisedManager returns a Manager with one mixed listener on port, the
// name of the group it routes through and a func that deletes the listener
// without applying; nothing is applied yet.
func newSupervisedManager(t *testing.T, port int) (*Manager, string, func()) {
	t.Helper()
	return newSupervisedManagerWith(t, port)
}

// newSupervisedManagerWith is newSupervisedManager with one more mixed
// listener on each of extra; the returned func deletes only the first.
func newSupervisedManagerWith(t *testing.T, port int, extra ...int) (*Manager, string, func()) {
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
		Name: "supervised", Strategy: "manual", SourceSpec: proxygroup.SourceSpec{IncludeDirect: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	listener, err := listeners.Create(ctx, listenerservice.CreateRequest{
		Name: "supervised-mixed", Kind: "mixed", BindAddress: "127.0.0.1", Port: port, ProxyGroupID: group.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	for index, extraPort := range extra {
		if _, err := listeners.Create(ctx, listenerservice.CreateRequest{
			Name: "supervised-extra-" + strconv.Itoa(index), Kind: "mixed", BindAddress: "127.0.0.1",
			Port: extraPort, ProxyGroupID: group.ID,
		}); err != nil {
			t.Fatal(err)
		}
	}
	removeListener := func() {
		if err := listeners.Delete(ctx, listener.ID, listener.Version); err != nil {
			t.Fatal(err)
		}
	}
	return manager, group.Name, removeListener
}

// While Apply keeps failing the supervisor keeps retrying within the circuit
// breaker and then stops, keeping the cause readable. A taken port no longer
// fails Apply (ports.go), so a binary that rejects every document does.
func TestSupervisorApplyRetriesStopAtTheBreaker(t *testing.T) {
	manager, _, _ := newSupervisedManager(t, reservePort(t))
	rejecting, err := exec.LookPath("false")
	if err != nil {
		t.Skip("false is not available")
	}
	manager.binary = rejecting
	done := make(chan struct{})
	close(done)
	manager.sup = &supervisor{cancel: func() {}, supervisorDone: supervisorDone{done: done}}
	ctx := context.Background()
	if err := manager.Apply(ctx); err == nil {
		t.Fatal("Apply() succeeded with a binary that rejects every document")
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
	if !strings.Contains(status.LastError, supervisorTrippedPrefix) || !strings.Contains(status.LastError, "validation failed") {
		t.Fatalf("LastError = %q, want the breaker and the last failure", status.LastError)
	}
}

// A Mihomo that died and was restarted by the supervisor is reported
// running again, so controller calls stop failing with ErrNotRunning.
func TestSupervisorReportsRestartedMihomoRunning(t *testing.T) {
	manager, groupName, _ := newSupervisedManager(t, reservePort(t))
	ctx := context.Background()
	if err := manager.Apply(ctx); err != nil {
		t.Fatalf("Apply() = %v", err)
	}
	manager.mu.Lock()
	item := manager.process
	manager.mu.Unlock()
	if err := syscall.Kill(item.pid, syscall.SIGKILL); err != nil {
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

// Removing the last listener leaves the data plane idle and Mihomo stopped.
// The active.yaml the earlier Apply published is stale then; a supervisor
// tick must not start it, or the removed listener comes back.
func TestSupervisorLeavesAnIdleDataPlaneStopped(t *testing.T) {
	port := reservePort(t)
	manager, _, removeListener := newSupervisedManager(t, port)
	ctx := context.Background()
	if err := manager.Apply(ctx); err != nil {
		t.Fatalf("Apply() = %v", err)
	}
	removeListener()
	if err := manager.Apply(ctx); err != nil {
		t.Fatalf("Apply() without listeners = %v", err)
	}
	if status := manager.Status(); status.Running || status.State != "idle" {
		t.Fatalf("status after the last listener went = %+v, want idle", status)
	}

	manager.superviseOnce(ctx)

	if status := manager.Status(); status.Running || status.State != "idle" || status.PID != 0 {
		t.Fatalf("status after a supervisor tick = %+v, want still idle", status)
	}
	if portListening(port) {
		t.Fatalf("removed listener port %d is served again", port)
	}
}

// countingClientSource serves one client document and counts the compiles
// that read it.
type countingClientSource struct {
	document clientprofile.Document
	reads    *int
}

func (s countingClientSource) ClientDocument(context.Context) (clientprofile.Document, error) {
	*s.reads++
	return s.document, nil
}

// The client TUN stays off while Clash's TUN is up. Once that TUN goes away,
// a supervisor tick must compile and apply again so hx-pxy's TUN comes back
// without the user touching anything; while it is still up, ticks leave the
// running document alone.
func TestSupervisorReappliesWhenTheForeignTUNGoesAway(t *testing.T) {
	manager, _, _ := newSupervisedManager(t, reservePort(t))
	reads := 0
	manager.compiler.SetClientSource(countingClientSource{reads: &reads, document: clientprofile.Document{
		Config: map[string]any{"rules": []any{"MATCH,DIRECT"}},
		Mode:   clientprofile.ModeRule,
		TUN:    true,
		Ports:  clientprofile.Ports{Mixed: reservePort(t)},
	}})
	foreign := []string{"Mihomo"}
	manager.compiler.foreignTUNs = func() []string { return foreign }
	manager.compiler.tunCapable = func() bool { return true }
	ctx := context.Background()
	if err := manager.Apply(ctx); err != nil {
		t.Fatalf("Apply() with a foreign TUN up = %v", err)
	}
	if status := manager.Status(); !status.Running || status.TUNWithheld != clientprofile.TUNReasonForeignTUN {
		t.Fatalf("status = %+v, want running without the TUN, withheld foreign_tun", status)
	}

	applied := reads
	manager.superviseOnce(ctx)
	if reads != applied {
		t.Fatalf("supervisor compiled again while the foreign TUN is still up")
	}

	foreign = nil
	manager.superviseOnce(ctx)
	if reads != applied+1 {
		t.Fatalf("compiles after the foreign TUN went = %d, want one Apply to bring the TUN back", reads-applied)
	}
}

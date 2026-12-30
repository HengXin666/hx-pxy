package mihomo

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	listenerservice "github.com/HengXin666/hx-pxy/internal/listener"
	"github.com/HengXin666/hx-pxy/internal/proxygroup"
	"github.com/HengXin666/hx-pxy/internal/secret"
	"github.com/HengXin666/hx-pxy/internal/store"
)

// closeStoppingDataPlane closes a test Manager the way the tray 退出 does, so
// no Mihomo outlives the test.
func closeStoppingDataPlane(t *testing.T, manager *Manager) {
	t.Helper()
	_ = os.MkdirAll(filepath.Dir(manager.stopMarker), 0o700)
	if err := os.WriteFile(manager.stopMarker, nil, 0o600); err != nil {
		t.Errorf("write stop marker: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := manager.Close(ctx); err != nil {
		t.Errorf("Close() error = %v", err)
	}
}

// adoptFixture is one desired state (a DIRECT group behind a mixed listener)
// that several Managers on the same runtime directory apply in turn, the way
// successive hx-pxyd processes do.
type adoptFixture struct {
	binary    string
	active    string
	compiler  *Compiler
	listeners *listenerservice.Service
	groupID   string
	port      int
	echo      string
}

func newAdoptFixture(t *testing.T) *adoptFixture {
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
	t.Cleanup(func() { _ = database.Close() })
	box, err := secret.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	compiler, err := NewCompiler(database, box)
	if err != nil {
		t.Fatal(err)
	}
	groups, err := proxygroup.NewService(database, deferredApply{})
	if err != nil {
		t.Fatal(err)
	}
	listeners, err := listenerservice.NewService(database, box, deferredApply{})
	if err != nil {
		t.Fatal(err)
	}
	group, err := groups.Create(ctx, proxygroup.CreateRequest{
		Name: "adopt-direct", Strategy: "manual", SourceSpec: proxygroup.SourceSpec{IncludeDirect: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	fixture := &adoptFixture{
		binary: binary, active: filepath.Join(directory, "runtime", "active.yaml"),
		compiler: compiler, listeners: listeners, groupID: group.ID, port: reservePort(t), echo: startEchoServer(t),
	}
	fixture.addListener(t, "adopt-mixed", fixture.port)
	return fixture
}

func (f *adoptFixture) addListener(t *testing.T, name string, port int) {
	t.Helper()
	_, err := f.listeners.Create(context.Background(), listenerservice.CreateRequest{
		Name: name, Kind: "mixed", BindAddress: "127.0.0.1", Port: port, ProxyGroupID: f.groupID,
	})
	if err != nil {
		t.Fatal(err)
	}
}

// manager is one hx-pxyd's Manager; the test's cleanup stops what it runs.
func (f *adoptFixture) manager(t *testing.T, options ...ManagerOption) *Manager {
	t.Helper()
	manager, err := NewManager(f.compiler, f.binary, f.active, slog.New(slog.NewTextHandler(io.Discard, nil)), options...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { closeStoppingDataPlane(t, manager) })
	return manager
}

// applied applies on a fresh Manager and returns its Mihomo pid, killed at
// the end of the test whoever owns it then.
func (f *adoptFixture) applied(t *testing.T, options ...ManagerOption) (*Manager, int) {
	t.Helper()
	manager := f.manager(t, options...)
	if err := manager.Apply(context.Background()); err != nil {
		t.Fatalf("Apply() = %v", err)
	}
	pid := manager.Status().PID
	if pid <= 0 {
		t.Fatalf("status after Apply = %+v, want a pid", manager.Status())
	}
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	waitForwarding(t, f.port, "", "")
	return manager, pid
}

// detach closes manager the way an hx-pxyd restart does: no stop marker.
func detach(t *testing.T, manager *Manager) {
	t.Helper()
	if err := manager.Close(context.Background()); err != nil {
		t.Fatalf("Close() = %v", err)
	}
}

type proxiedConn struct {
	net.Conn
	reader *bufio.Reader
}

// dial opens a CONNECT tunnel through the mixed listener to the echo server.
func (f *adoptFixture) dial(t *testing.T) *proxiedConn {
	t.Helper()
	conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", f.port), 3*time.Second)
	if err != nil {
		t.Fatalf("dial mixed listener: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	fmt.Fprintf(conn, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", f.echo, f.echo)
	reader := bufio.NewReader(conn)
	status, err := reader.ReadString('\n')
	if err != nil || !strings.Contains(status, " 200") {
		t.Fatalf("CONNECT answer = %q, %v", status, err)
	}
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("read CONNECT headers: %v", err)
		}
		if line == "\r\n" {
			break
		}
	}
	proxied := &proxiedConn{Conn: conn, reader: reader}
	proxied.echoes(t, "hello")
	return proxied
}

// echoes sends one line and fails the test unless it comes back.
func (c *proxiedConn) echoes(t *testing.T, line string) {
	t.Helper()
	if err := c.tryEcho(line); err != nil {
		t.Fatalf("echo %q through Mihomo: %v", line, err)
	}
}

func (c *proxiedConn) tryEcho(line string) error {
	_ = c.SetDeadline(time.Now().Add(3 * time.Second))
	if _, err := io.WriteString(c, line+"\n"); err != nil {
		return err
	}
	got, err := c.reader.ReadString('\n')
	if err != nil {
		return err
	}
	if got != line+"\n" {
		return fmt.Errorf("echoed %q", got)
	}
	return nil
}

func startEchoServer(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				_, _ = io.Copy(conn, conn)
			}()
		}
	}()
	return listener.Addr().String()
}

func processAlive(pid int) bool { return syscall.Kill(pid, 0) == nil }

// waitGone waits for pid to be reaped; an exited child stays a zombie until
// its parent's Wait collects it.
func waitGone(t *testing.T, pid int) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for processAlive(pid) {
		if time.Now().After(deadline) {
			t.Fatalf("Mihomo pid %d is still alive", pid)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// An hx-pxyd restart leaves Mihomo and its connections alone: the next
// Manager adopts the same process and hot-reloads it.
func TestRestartedManagerAdoptsRunningMihomoAndKeepsConnections(t *testing.T) {
	fixture := newAdoptFixture(t)
	first, pid := fixture.applied(t)
	conn := fixture.dial(t)

	detach(t, first)
	if !processAlive(pid) {
		t.Fatalf("Mihomo %d died with its Manager", pid)
	}
	conn.echoes(t, "between managers")

	second := fixture.manager(t)
	if status := second.Status(); !status.Adopted || status.PID != pid || !status.Running || status.PendingRestart != "" {
		t.Fatalf("status before the first Apply = %+v, want pid %d adopted and running", status, pid)
	}
	if err := second.Apply(context.Background()); err != nil {
		t.Fatalf("Apply() on the adopted Mihomo = %v", err)
	}
	if status := second.Status(); status.PID != pid || !status.Running || status.State != "running" {
		t.Fatalf("status after Apply = %+v, want pid %d running", status, pid)
	}
	conn.echoes(t, "after adoption")
	fixture.dial(t).echoes(t, "new connection")
}

// A record lost to kill -9 of an older hx-pxyd: the Mihomo serving this
// runtime directory is still found by its command line.
func TestMihomoWithoutARecordIsAdoptedByItsCommandLine(t *testing.T) {
	fixture := newAdoptFixture(t)
	first, pid := fixture.applied(t)
	detach(t, first)
	if err := os.Remove(first.recordPath()); err != nil {
		t.Fatal(err)
	}
	second := fixture.manager(t)
	if status := second.Status(); !status.Adopted || status.PID != pid {
		t.Fatalf("status = %+v, want pid %d adopted", status, pid)
	}
	if _, err := os.Stat(second.recordPath()); err != nil {
		t.Fatalf("adopting without a record did not write one: %v", err)
	}
}

// The tray 退出 writes the marker: Close then stops Mihomo and leaves nothing
// for the next hx-pxyd to adopt.
func TestCloseStopsMihomoWhenTheStopMarkerExists(t *testing.T) {
	fixture := newAdoptFixture(t)
	manager, pid := fixture.applied(t)
	closeStoppingDataPlane(t, manager)
	waitGone(t, pid)
	for _, path := range []string{manager.recordPath(), manager.stopMarker} {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s after a stopping Close: %v, want removed", filepath.Base(path), err)
		}
	}
}

// A configuration change is a hot reload: the established connection keeps
// flowing through the same Mihomo.
func TestHotReloadKeepsEstablishedConnections(t *testing.T) {
	fixture := newAdoptFixture(t)
	manager, pid := fixture.applied(t)
	conn := fixture.dial(t)
	fixture.addListener(t, "adopt-second", reservePort(t))
	if err := manager.Apply(context.Background()); err != nil {
		t.Fatalf("Apply() of the changed document = %v", err)
	}
	if status := manager.Status(); status.PID != pid || status.ListenerCount != 2 {
		t.Fatalf("status after reload = %+v, want pid %d with 2 listeners", status, pid)
	}
	conn.echoes(t, "after reload")
}

// adoptOutdated leaves a running Mihomo whose record names an older version,
// as after an update that replaced the binary, and adopts it.
func adoptOutdated(t *testing.T, fixture *adoptFixture, drainTimeout time.Duration) (*Manager, int, *proxiedConn) {
	t.Helper()
	first, pid := fixture.applied(t)
	detach(t, first)
	content, err := os.ReadFile(first.recordPath())
	if err != nil {
		t.Fatal(err)
	}
	var record processRecord
	if err := json.Unmarshal(content, &record); err != nil {
		t.Fatal(err)
	}
	record.Version = "Mihomo Meta v0.0.1-outdated"
	if content, err = json.Marshal(record); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(first.recordPath(), content, 0o600); err != nil {
		t.Fatal(err)
	}
	second := fixture.manager(t, WithDrainTimeout(drainTimeout))
	if err := second.Apply(context.Background()); err != nil {
		t.Fatalf("Apply() = %v", err)
	}
	if status := second.Status(); status.PID != pid || !status.Adopted || status.PendingRestart != restartBinaryUpdated {
		t.Fatalf("status = %+v, want pid %d adopted with a pending restart", status, pid)
	}
	return second, pid, fixture.dial(t)
}

// replaced fails unless the supervisor swapped pid for a fresh, serving Mihomo.
func replaced(t *testing.T, fixture *adoptFixture, manager *Manager, pid int) {
	t.Helper()
	status := manager.Status()
	if status.PID == pid || status.PID <= 0 || !status.Running || status.Adopted || status.PendingRestart != "" {
		t.Fatalf("status after the drain = %+v, want a new running Mihomo instead of %d", status, pid)
	}
	t.Cleanup(func() { _ = syscall.Kill(status.PID, syscall.SIGKILL) })
	waitGone(t, pid)
	waitForwarding(t, fixture.port, "", "")
	fixture.dial(t).echoes(t, "on the new binary")
}

// An outdated adopted Mihomo serves its connections until they end, then
// the supervisor restarts it on the current binary.
func TestOutdatedMihomoIsReplacedOnceItsConnectionsDrain(t *testing.T) {
	fixture := newAdoptFixture(t)
	manager, pid, conn := adoptOutdated(t, fixture, time.Hour)
	ctx := context.Background()

	manager.superviseOnce(ctx)
	if got := manager.Status().PID; got != pid {
		t.Fatalf("supervisor replaced Mihomo %d with %d while a connection was open", pid, got)
	}
	conn.echoes(t, "still draining")

	_ = conn.Close()
	deadline := time.Now().Add(3 * time.Second)
	for {
		manager.mu.Lock()
		count, err := manager.activeConnectionCount(ctx)
		manager.mu.Unlock()
		if err == nil && count == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("connections did not drain: %d, %v", count, err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	manager.superviseOnce(ctx)
	replaced(t, fixture, manager, pid)
}

// The drain timeout bounds the wait: past it, the outdated Mihomo is
// replaced even with a connection open.
func TestOutdatedMihomoIsReplacedWhenTheDrainTimesOut(t *testing.T) {
	fixture := newAdoptFixture(t)
	manager, pid, _ := adoptOutdated(t, fixture, 0)
	manager.superviseOnce(context.Background())
	replaced(t, fixture, manager, pid)
}

// A record whose pid is gone, or now belongs to another process, is removed
// and nothing is adopted.
func TestStaleProcessRecordIsDiscarded(t *testing.T) {
	binary, err := exec.LookPath("mihomo")
	if err != nil {
		binary = "mihomo"
	}
	directory := t.TempDir()
	database, err := store.Open(context.Background(), filepath.Join(directory, "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	box, _ := secret.New(make([]byte, 32))
	compiler, err := NewCompiler(database, box)
	if err != nil {
		t.Fatal(err)
	}
	active := filepath.Join(directory, "runtime", "active.yaml")
	if err := os.MkdirAll(filepath.Dir(active), 0o700); err != nil {
		t.Fatal(err)
	}
	ownStart, err := processStartTime(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	for name, record := range map[string]processRecord{
		"dead pid":         {PID: 1 << 22, StartTime: 1, Binary: binary, Config: active},
		"reused pid":       {PID: os.Getpid(), StartTime: ownStart + 1, Binary: binary, Config: active},
		"other executable": {PID: os.Getpid(), StartTime: ownStart, Binary: binary, Config: active},
	} {
		content, _ := json.Marshal(record)
		recordPath := filepath.Join(filepath.Dir(active), processRecordName)
		if err := os.WriteFile(recordPath, content, 0o600); err != nil {
			t.Fatal(err)
		}
		manager, err := NewManager(compiler, binary, active, slog.New(slog.NewTextHandler(io.Discard, nil)))
		if err != nil {
			t.Fatal(err)
		}
		if status := manager.Status(); status.Adopted || status.PID != 0 || status.Running {
			t.Errorf("%s: status = %+v, want nothing adopted", name, status)
		}
		if _, err := os.Stat(recordPath); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s: record still present: %v", name, err)
		}
	}
}

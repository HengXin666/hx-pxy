//go:build linux

package portforward

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// persistentSupervisor is a supervisor recording its ssh in dir, as
// cmd/hx-pxyd runs it.
func persistentSupervisor(dir string) *Supervisor {
	supervisor := NewSupervisor(os.Args[0], fastBackoff, nil, nil)
	supervisor.persistIn(dir, filepath.Join(dir, "stop-on-exit"))
	return supervisor
}

// killRecorded kills, at cleanup, every ssh recorded in dir: a detached
// ssh outlives the supervisor that started it. Register it before the
// supervisors so it runs after them.
func killRecorded(t *testing.T, dir string) {
	t.Helper()
	t.Cleanup(func() {
		for _, id := range (records{dir: dir}).ids() {
			if record, ok := (records{dir: dir}).read(id); ok && record.owned() {
				_ = syscall.Kill(record.PID, syscall.SIGKILL)
			}
		}
	})
}

// runSupervisor runs one supervisor "daemon" and returns its shutdown,
// which waits for Run to return.
func runSupervisor(t *testing.T, supervisor *Supervisor) func() {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		_ = supervisor.Run(ctx)
		close(done)
	}()
	stop := func() {
		cancel()
		<-done
	}
	t.Cleanup(stop)
	return stop
}

func waitRunning(t *testing.T, supervisor *Supervisor, id string) {
	t.Helper()
	eventually(t, id+" running", func() bool {
		status, _ := supervisor.Status(id)
		return status.State == StateRunning
	})
}

func recordedPID(t *testing.T, dir, id string) int {
	t.Helper()
	record, ok := (records{dir: dir}).read(id)
	if !ok || !record.owned() {
		t.Fatalf("no live ssh recorded for %s: %+v", id, record)
	}
	return record.PID
}

func TestRestartedSupervisorAdoptsRunningSSH(t *testing.T) {
	useFakeSSH(t, "listen")
	dir := t.TempDir()
	killRecorded(t, dir)
	forward := testForward("a", freePort(t))

	first := persistentSupervisor(dir)
	first.Sync([]Forward{forward})
	stopFirst := runSupervisor(t, first)
	waitRunning(t, first, "a")
	pid := recordedPID(t, dir, "a")
	stopFirst()

	if !dialable(forward.LocalAddress()) {
		t.Fatal("local port closed when the daemon stopped")
	}
	second := persistentSupervisor(dir)
	second.Sync([]Forward{forward})
	runSupervisor(t, second)
	waitRunning(t, second, "a")
	if got := recordedPID(t, dir, "a"); got != pid {
		t.Fatalf("pid after restart = %d, want the adopted %d", got, pid)
	}
	if !dialable(forward.LocalAddress()) {
		t.Fatal("local port does not accept after adoption")
	}
	status, _ := second.Status("a")
	if status.Restarts != 0 || status.LastError != "" {
		t.Fatalf("status = %+v, want an untouched adoption", status)
	}
}

func TestRestartedServiceAdoptsRunningSSH(t *testing.T) {
	useFakeSSH(t, "listen")
	dir := t.TempDir()
	killRecorded(t, dir)
	database := openStore(t)
	newService := func() *Service {
		service, err := NewService(database, WithSSHCommand(os.Args[0]), WithBackoff(fastBackoff), WithStateDirectory(dir))
		if err != nil {
			t.Fatal(err)
		}
		return service
	}
	ctx := context.Background()
	first := newService()
	firstCtx, cancelFirst := context.WithCancel(ctx)
	firstDone := make(chan error, 1)
	go func() { firstDone <- first.Run(firstCtx) }()
	t.Cleanup(cancelFirst)
	created, err := first.Create(ctx, Input{Target: "loli@192.0.2.10", LocalPort: freePort(t), RemotePort: 8787})
	if err != nil {
		t.Fatal(err)
	}
	waitRunning(t, first.supervisor, created.ID)
	pid := recordedPID(t, dir, created.ID)
	cancelFirst()
	if err := <-firstDone; err != nil {
		t.Fatal(err)
	}

	second := newService()
	runService(t, second)
	eventually(t, "adopted forward running", func() bool {
		view, _ := second.Get(ctx, created.ID)
		return view.Status.State == StateRunning
	})
	if got := recordedPID(t, dir, created.ID); got != pid {
		t.Fatalf("pid after service restart = %d, want %d", got, pid)
	}
	if !dialable(created.LocalAddress) {
		t.Fatal("local port does not accept")
	}
}

func TestDisableStopsDetachedSSHAndDropsRecord(t *testing.T) {
	useFakeSSH(t, "listen")
	dir := t.TempDir()
	killRecorded(t, dir)
	forward := testForward("a", freePort(t))
	supervisor := persistentSupervisor(dir)
	supervisor.Sync([]Forward{forward})
	runSupervisor(t, supervisor)
	waitRunning(t, supervisor, "a")
	record, _ := (records{dir: dir}).read("a")

	forward.Enabled = false
	supervisor.Sync([]Forward{forward})
	eventually(t, "ssh gone", func() bool { return !processLive(record.PID, record.StartTime) })
	eventually(t, "record and log gone", func() bool {
		_, recordErr := os.Stat(filepath.Join(dir, "a.pid"))
		_, logErr := os.Stat(filepath.Join(dir, "a.log"))
		return os.IsNotExist(recordErr) && os.IsNotExist(logErr)
	})
}

func TestForwardDisabledWhileDaemonDownIsStopped(t *testing.T) {
	useFakeSSH(t, "listen")
	dir := t.TempDir()
	killRecorded(t, dir)
	forward := testForward("a", freePort(t))
	first := persistentSupervisor(dir)
	first.Sync([]Forward{forward})
	stopFirst := runSupervisor(t, first)
	waitRunning(t, first, "a")
	record, _ := (records{dir: dir}).read("a")
	stopFirst()

	forward.Enabled = false
	second := persistentSupervisor(dir)
	second.Sync([]Forward{forward})
	runSupervisor(t, second)
	eventually(t, "orphaned ssh stopped", func() bool { return !processLive(record.PID, record.StartTime) })
	if _, err := os.Stat(filepath.Join(dir, "a.pid")); !os.IsNotExist(err) {
		t.Fatalf("record still there: %v", err)
	}
}

func TestStopOnExitMarkerStopsSSHWithDaemon(t *testing.T) {
	useFakeSSH(t, "listen")
	dir := t.TempDir()
	killRecorded(t, dir)
	forward := testForward("a", freePort(t))
	supervisor := persistentSupervisor(dir)
	supervisor.Sync([]Forward{forward})
	stop := runSupervisor(t, supervisor)
	waitRunning(t, supervisor, "a")
	record, _ := (records{dir: dir}).read("a")
	if err := os.WriteFile(filepath.Join(dir, "stop-on-exit"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	stop()
	if processLive(record.PID, record.StartTime) {
		t.Fatal("ssh still runs after a quit with the stop marker")
	}
}

func TestForwardEditedWhileDaemonDownRestartsSSH(t *testing.T) {
	dir := useFakeSSH(t, "listen")
	state := t.TempDir()
	killRecorded(t, state)
	forward := testForward("a", freePort(t))
	first := persistentSupervisor(state)
	first.Sync([]Forward{forward})
	stopFirst := runSupervisor(t, first)
	waitRunning(t, first, "a")
	old, _ := (records{dir: state}).read("a")
	stopFirst()

	forward.RemotePort = 9999
	second := persistentSupervisor(state)
	second.Sync([]Forward{forward})
	runSupervisor(t, second)
	waitRunning(t, second, "a")
	if processLive(old.PID, old.StartTime) {
		t.Fatal("ssh with the old command line still runs")
	}
	if pid := recordedPID(t, state, "a"); pid == old.PID {
		t.Fatalf("pid %d kept after an edit", pid)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "args"))
	if err != nil {
		t.Fatal(err)
	}
	if want := ":127.0.0.1:9999\n"; !strings.Contains(string(raw), want) {
		t.Fatalf("new ssh args %q lack %q", raw, want)
	}
}

func TestStaleRecordsAreDiscarded(t *testing.T) {
	useFakeSSH(t, "listen")
	state := t.TempDir()
	killRecorded(t, state)
	if err := os.MkdirAll(state, 0o700); err != nil {
		t.Fatal(err)
	}
	// "dead": a pid that exited. "reused": a live process that is not our ssh.
	dead := exec.Command("true")
	if err := dead.Run(); err != nil {
		t.Skip("no true binary:", err)
	}
	other := exec.Command("sleep", "60")
	if err := other.Start(); err != nil {
		t.Skip("no sleep binary:", err)
	}
	t.Cleanup(func() {
		_ = other.Process.Kill()
		_ = other.Wait()
	})
	otherStart, err := processStartTime(other.Process.Pid)
	if err != nil {
		t.Fatal(err)
	}
	deadForward, reusedForward := testForward("dead", freePort(t)), testForward("reused", freePort(t))
	store := records{dir: state}
	for _, record := range []processRecord{
		{ID: "dead", PID: dead.Process.Pid, StartTime: 1, Command: os.Args[0], Args: deadForward.spec().sshArguments()},
		{ID: "reused", PID: other.Process.Pid, StartTime: otherStart, Command: os.Args[0], Args: reusedForward.spec().sshArguments()},
	} {
		if err := store.write(record); err != nil {
			t.Fatal(err)
		}
	}

	supervisor := persistentSupervisor(state)
	supervisor.Sync([]Forward{deadForward, reusedForward})
	runSupervisor(t, supervisor)
	waitRunning(t, supervisor, "dead")
	waitRunning(t, supervisor, "reused")
	if !processLive(other.Process.Pid, otherStart) {
		t.Fatal("an unrelated process behind a reused pid was signalled")
	}
	for _, id := range []string{"dead", "reused"} {
		pid := recordedPID(t, state, id)
		if pid == dead.Process.Pid || pid == other.Process.Pid {
			t.Fatalf("%s adopted the stale pid %d", id, pid)
		}
	}
}

func TestDetachedSSHReportsLastStderrLineFromLog(t *testing.T) {
	useFakeSSH(t, "fail")
	dir := t.TempDir()
	killRecorded(t, dir)
	supervisor := persistentSupervisor(dir)
	supervisor.Sync([]Forward{testForward("a", freePort(t))})
	runSupervisor(t, supervisor)
	eventually(t, "failed", func() bool {
		status, _ := supervisor.Status("a")
		return status.State == StateFailed
	})
	status, _ := supervisor.Status("a")
	if status.LastError != "ssh: connect to host 192.0.2.10 port 22: Connection refused" {
		t.Fatalf("lastError = %q", status.LastError)
	}
	if _, err := os.Stat(filepath.Join(dir, "a.pid")); !os.IsNotExist(err) {
		t.Fatalf("record of an exited ssh kept: %v", err)
	}
}

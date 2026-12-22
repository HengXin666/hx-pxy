package portforward

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func testForward(id string, port int) Forward {
	return Forward{ID: id, Name: id, Target: "loli@192.0.2.10", LocalHost: "127.0.0.1", LocalPort: port,
		RemoteHost: "127.0.0.1", RemotePort: 8787, Enabled: true}
}

func startSupervisor(t *testing.T, supervisor *Supervisor) context.CancelFunc {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		_ = supervisor.Run(ctx)
		close(done)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	return cancel
}

func TestSupervisorRunsForwardAndPassesSSHArguments(t *testing.T) {
	dir := useFakeSSH(t, "listen")
	port := freePort(t)
	supervisor := NewSupervisor(os.Args[0], fastBackoff, nil, nil)
	supervisor.Sync([]Forward{testForward("a", port)})
	startSupervisor(t, supervisor)

	eventually(t, "running", func() bool {
		status, _ := supervisor.Status("a")
		return status.State == StateRunning && status.Healthy
	})
	if !dialable(testForward("a", port).LocalAddress()) {
		t.Fatal("local port does not accept")
	}
	raw, err := os.ReadFile(filepath.Join(dir, "args"))
	if err != nil {
		t.Fatal(err)
	}
	args := strings.Split(string(raw), "\n")
	want := []string{"-N", "-T", "-o", "BatchMode=yes", "-o", "ExitOnForwardFailure=yes", "-o", "ConnectTimeout=10",
		"-o", "ServerAliveInterval=15", "-o", "ServerAliveCountMax=3",
		"-L", "127.0.0.1:" + strconv.Itoa(port) + ":127.0.0.1:8787", "-l", "loli", "--", "192.0.2.10"}
	if strings.Join(args, " ") != strings.Join(want, " ") {
		t.Fatalf("ssh args = %q, want %q", args, want)
	}
}

func TestSupervisorRestartsWithBackoffUntilRunning(t *testing.T) {
	useFakeSSH(t, "flaky:2")
	port := freePort(t)
	supervisor := NewSupervisor(os.Args[0], fastBackoff, nil, nil)
	supervisor.Sync([]Forward{testForward("a", port)})
	startSupervisor(t, supervisor)

	eventually(t, "running after two failures", func() bool {
		status, _ := supervisor.Status("a")
		return status.State == StateRunning
	})
	status, _ := supervisor.Status("a")
	if status.Restarts != 2 || status.LastError != "" || status.NextRetryAt != nil {
		t.Fatalf("status = %+v, want 2 restarts and no error", status)
	}
}

func TestSupervisorReportsLastStderrLineAndBacksOff(t *testing.T) {
	useFakeSSH(t, "fail")
	backoff := Backoff{Min: 100 * time.Millisecond, Max: 200 * time.Millisecond, Stable: time.Hour}
	supervisor := NewSupervisor(os.Args[0], backoff, nil, nil)
	supervisor.Sync([]Forward{testForward("a", freePort(t))})
	startSupervisor(t, supervisor)

	eventually(t, "failed", func() bool {
		status, _ := supervisor.Status("a")
		return status.State == StateFailed
	})
	status, _ := supervisor.Status("a")
	if status.LastError != "ssh: connect to host 192.0.2.10 port 22: Connection refused" {
		t.Fatalf("lastError = %q", status.LastError)
	}
	if status.NextRetryAt == nil || status.NextRetryAt.Before(status.Since) {
		t.Fatalf("nextRetryAt = %v, since %v", status.NextRetryAt, status.Since)
	}
	// 100ms then 200ms capped: in one second at most ~6 attempts, never a tight loop.
	time.Sleep(time.Second)
	status, _ = supervisor.Status("a")
	if status.Restarts < 3 || status.Restarts > 8 {
		t.Fatalf("restarts after 1s = %d, want 3-8 with 100-200ms backoff", status.Restarts)
	}
}

func TestSupervisorStopsDisabledForwardAndExitsCleanly(t *testing.T) {
	useFakeSSH(t, "listen")
	first, second := freePort(t), freePort(t)
	changes := make(chan struct{}, 64)
	supervisor := NewSupervisor(os.Args[0], fastBackoff, nil, func() {
		select {
		case changes <- struct{}{}:
		default:
		}
	})
	supervisor.Sync([]Forward{testForward("a", first), testForward("b", second)})
	cancel := startSupervisor(t, supervisor)
	for _, id := range []string{"a", "b"} {
		eventually(t, id+" running", func() bool {
			status, _ := supervisor.Status(id)
			return status.State == StateRunning
		})
	}
	if len(changes) == 0 {
		t.Fatal("no change notifications")
	}

	disabled := testForward("a", first)
	disabled.Enabled = false
	supervisor.Sync([]Forward{disabled, testForward("b", second)})
	if _, ok := supervisor.Status("a"); ok {
		t.Fatal("disabled forward still has a status")
	}
	eventually(t, "a's port freed", func() bool { return !dialable(disabled.LocalAddress()) })

	cancel()
	eventually(t, "b's port freed on shutdown", func() bool { return !dialable(testForward("b", second).LocalAddress()) })
}

func TestSupervisorRestartSkipsBackoff(t *testing.T) {
	useFakeSSH(t, "listen")
	port := freePort(t)
	supervisor := NewSupervisor(os.Args[0], fastBackoff, nil, nil)
	supervisor.Sync([]Forward{testForward("a", port)})
	startSupervisor(t, supervisor)
	eventually(t, "running", func() bool {
		status, _ := supervisor.Status("a")
		return status.State == StateRunning
	})
	if !supervisor.Restart("a") {
		t.Fatal("restart refused")
	}
	eventually(t, "running again", func() bool {
		status, _ := supervisor.Status("a")
		return status.State == StateRunning && status.Restarts == 1
	})
	if supervisor.Restart("missing") {
		t.Fatal("restart of an unknown forward accepted")
	}
}

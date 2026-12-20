package mihomo

import (
	"context"
	"net"
	"os"
	"runtime"
	"strconv"
	"testing"
)

// Another proxy client holds one listener port while the daemon starts: the
// data plane comes up serving everything else and names the conflict. Once
// the port is free, one supervisor tick takes it back.
//
// A server listener stands in for the client mixed port (the move itself is
// covered by TestDegradeMovesATakenClientPort): the client profile needs a
// client source and TUN handling this runtime test does not need.
func TestSupervisorServesAroundATakenPortAndTakesItBack(t *testing.T) {
	blocker, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	taken := blocker.Addr().(*net.TCPAddr).Port
	free := reservePort(t)
	manager, _, _ := newSupervisedManagerWith(t, taken, free)
	ctx := context.Background()

	if err := manager.Apply(ctx); err != nil {
		_ = blocker.Close()
		t.Fatalf("Apply() with one port taken = %v, want the rest served", err)
	}
	status := manager.Status()
	if status.State != "running" || !status.Running || status.ListenerCount != 1 {
		_ = blocker.Close()
		t.Fatalf("status with one port taken = %+v, want running with one listener", status)
	}
	if len(status.Conflicts) != 1 || status.Conflicts[0].Port != taken {
		_ = blocker.Close()
		t.Fatalf("conflicts = %+v, want port %d", status.Conflicts, taken)
	}
	if runtime.GOOS == "linux" && status.Conflicts[0].PID != os.Getpid() {
		_ = blocker.Close()
		t.Fatalf("conflict owner = %d, want this test process %d", status.Conflicts[0].PID, os.Getpid())
	}
	if pid := status.PID; runtime.GOOS == "linux" && !portOwnedBy(pid, free) {
		_ = blocker.Close()
		t.Fatalf("Mihomo %d does not own the free listener port %d", pid, free)
	}

	if err := blocker.Close(); err != nil {
		t.Fatal(err)
	}
	manager.superviseOnce(ctx)

	status = manager.Status()
	if status.State != "running" || status.ListenerCount != 2 || len(status.Conflicts) != 0 {
		t.Fatalf("status after the port was freed = %+v, want both listeners and no conflict", status)
	}
	if runtime.GOOS == "linux" && !portOwnedBy(status.PID, taken) {
		t.Fatalf("Mihomo %d did not take port %d back", status.PID, taken)
	}
}

// R2: a port another process holds is not counted as served just because a
// dial reaches it; the supervisor applies again instead of reporting running.
func TestSupervisorDoesNotCountAForeignListenerAsServed(t *testing.T) {
	if !portOwnershipKnown {
		t.Skip("socket owners are not readable on this platform")
	}
	port := reservePort(t)
	other := reservePort(t)
	manager, _, _ := newSupervisedManagerWith(t, port, other)
	ctx := context.Background()
	if err := manager.Apply(ctx); err != nil {
		t.Fatalf("Apply() = %v", err)
	}
	manager.mu.Lock()
	if err := manager.stopLocked(ctx); err != nil {
		manager.mu.Unlock()
		t.Fatal(err)
	}
	manager.mu.Unlock()
	blocker, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		t.Fatal(err)
	}
	defer blocker.Close()

	manager.superviseOnce(ctx)

	status := manager.Status()
	if status.State != "running" || status.ListenerCount != 1 || len(status.Conflicts) != 1 || status.Conflicts[0].Port != port {
		t.Fatalf("status after a restart with the port held = %+v, want running without it and the conflict named", status)
	}
	manager.mu.Lock()
	served := manager.endpointServedLocked("127.0.0.1", port)
	manager.mu.Unlock()
	if served {
		t.Fatalf("port %d held by this test counted as served by Mihomo", port)
	}
}

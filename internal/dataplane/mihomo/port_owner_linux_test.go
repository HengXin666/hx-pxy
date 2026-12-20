//go:build linux

package mihomo

import (
	"net"
	"os"
	"testing"
)

// A listener of this process is owned by it and found as its owner; a port
// nobody listens on has neither.
func TestPortOwnerFindsTheListeningProcess(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	if !portOwnedBy(os.Getpid(), port) {
		t.Fatalf("portOwnedBy(self, %d) = false", port)
	}
	if portOwnedBy(1, port) && os.Getpid() != 1 {
		t.Fatalf("portOwnedBy(1, %d) = true for a port this process holds", port)
	}
	if pid, comm := portOwner(port); pid != os.Getpid() || comm == "" {
		t.Fatalf("portOwner(%d) = %d %q, want %d", port, pid, comm, os.Getpid())
	}
	_ = listener.Close()
	if portOwnedBy(os.Getpid(), port) {
		t.Fatalf("portOwnedBy(self, %d) = true after close", port)
	}
	if pid, _ := portOwner(port); pid != 0 {
		t.Fatalf("portOwner(%d) = %d after close, want 0", port, pid)
	}
}

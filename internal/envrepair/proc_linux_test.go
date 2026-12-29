//go:build linux

package envrepair

import (
	"os"
	"path/filepath"
	"testing"
)

// A /proc in a temp directory: one process holding one listening socket.
func TestProcReadsProcessesAndListeners(t *testing.T) {
	root := t.TempDir()
	write := func(path, content string) {
		t.Helper()
		full := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("42/stat", "42 (mi homo) S 1 42 42 0 -1 4194560 1 0 0 0 0 0 0 0 20 0 1 0 777 1 1")
	write("42/status", "Name:\tmihomo\nUid:\t1000\t1000\t1000\t1000\n")
	write("42/cmdline", "mihomo\x00-d\x00/run/x\x00")
	if err := os.MkdirAll(filepath.Join(root, "42", "fd"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("socket:[555]", filepath.Join(root, "42", "fd", "3")); err != nil {
		t.Fatal(err)
	}
	write("net/tcp", "  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode\n"+
		"   0: 0100007F:1ED2 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 555 1\n"+
		"   1: 0100007F:1ED3 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 556 1\n")
	processes := readProcesses(root)
	if len(processes) != 1 || processes[0].Comm != "mi homo" || processes[0].StartTime != 777 || processes[0].UID != 1000 ||
		len(processes[0].Args) != 3 || processes[0].Args[2] != "/run/x" {
		t.Fatalf("processes %+v", processes)
	}
	ports := listeningPorts(root)
	if ports[7890] != (Listener{PID: 42, UID: 1000}) || ports[7891] != (Listener{PID: 0, UID: 0}) {
		t.Fatalf("ports %+v", ports)
	}
}

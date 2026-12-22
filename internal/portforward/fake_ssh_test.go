package portforward

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/HengXin666/hx-pxy/internal/store"
)

// The test binary doubles as the fake ssh: with HXPF_FAKE_SSH set it reads
// the -L argument and behaves like ssh -N would.
//
//	listen      bind the local address and accept until killed (exit 255 with
//	            ssh's message when the address is taken, like ExitOnForwardFailure)
//	fail        print an ssh error and exit 255
//	flaky:N     fail the first N runs (counted in HXPF_FAKE_DIR), then listen
func TestMain(m *testing.M) {
	if mode := os.Getenv("HXPF_FAKE_SSH"); mode != "" {
		os.Exit(fakeSSH(mode, os.Args[1:]))
	}
	os.Exit(m.Run())
}

func fakeSSH(mode string, args []string) int {
	if dir := os.Getenv("HXPF_FAKE_DIR"); dir != "" {
		_ = os.WriteFile(filepath.Join(dir, "args"), []byte(strings.Join(args, "\n")), 0o600)
	}
	if count, ok := strings.CutPrefix(mode, "flaky:"); ok {
		limit, _ := strconv.Atoi(count)
		counter := filepath.Join(os.Getenv("HXPF_FAKE_DIR"), "runs")
		raw, _ := os.ReadFile(counter)
		runs, _ := strconv.Atoi(strings.TrimSpace(string(raw)))
		_ = os.WriteFile(counter, []byte(strconv.Itoa(runs+1)), 0o600)
		if runs < limit {
			mode = "fail"
		} else {
			mode = "listen"
		}
	}
	if mode == "fail" {
		fmt.Fprintln(os.Stderr, "debug1: connecting")
		fmt.Fprintln(os.Stderr, "ssh: connect to host 192.0.2.10 port 22: Connection refused")
		return 255
	}
	var spec string
	for index, arg := range args {
		if arg == "-L" && index+1 < len(args) {
			spec = args[index+1]
		}
	}
	parts := splitForward(spec)
	if len(parts) != 4 {
		fmt.Fprintln(os.Stderr, "bad -L")
		return 255
	}
	listener, err := net.Listen("tcp", net.JoinHostPort(parts[0], parts[1]))
	if err != nil {
		fmt.Fprintf(os.Stderr, "bind [%s]:%s: Address already in use\n", parts[0], parts[1])
		fmt.Fprintf(os.Stderr, "Could not request local forwarding.\n")
		return 255
	}
	for {
		connection, err := listener.Accept()
		if err != nil {
			return 255
		}
		_ = connection.Close()
	}
}

// useFakeSSH points children at the fake in the given mode.
func useFakeSSH(t *testing.T, mode string) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HXPF_FAKE_SSH", mode)
	t.Setenv("HXPF_FAKE_DIR", dir)
	return dir
}

var fastBackoff = Backoff{Min: 50 * time.Millisecond, Max: 400 * time.Millisecond, Stable: time.Hour}

func freePort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port
}

func eventually(t *testing.T, what string, check func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if check() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func openStore(t *testing.T) *store.Store {
	t.Helper()
	database, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "hx.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	return database
}

// runService starts the service's supervisor and stops it at cleanup.
func runService(t *testing.T, service *Service) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- service.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("Run: %v", err)
		}
	})
}

// fakeSystemctl simulates user units; an active unit holds its port.
type fakeSystemctl struct {
	mu        sync.Mutex
	active    map[string]bool
	enabled   map[string]bool
	ports     map[string]string // unit -> local address it binds while active
	listeners map[string]net.Listener
	calls     []string
	fail      map[string]bool // "verb unit" -> error
}

func newFakeSystemctl() *fakeSystemctl {
	return &fakeSystemctl{active: map[string]bool{}, enabled: map[string]bool{}, ports: map[string]string{},
		listeners: map[string]net.Listener{}, fail: map[string]bool{}}
}

func (f *fakeSystemctl) addUnit(t *testing.T, unit, address string) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ports[unit] = address
	f.enabled[unit] = true
	if err := f.startLocked(unit); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.stopLocked(unit)
	})
}

func (f *fakeSystemctl) startLocked(unit string) error {
	if f.active[unit] {
		return nil
	}
	listener, err := net.Listen("tcp", f.ports[unit])
	if err != nil {
		return err
	}
	f.listeners[unit], f.active[unit] = listener, true
	go func() {
		for {
			connection, err := listener.Accept()
			if err != nil {
				return
			}
			_ = connection.Close()
		}
	}()
	return nil
}

func (f *fakeSystemctl) stopLocked(unit string) {
	if listener := f.listeners[unit]; listener != nil {
		_ = listener.Close()
		delete(f.listeners, unit)
	}
	f.active[unit] = false
}

func (f *fakeSystemctl) run(_ context.Context, args ...string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	unit := args[len(args)-1]
	f.calls = append(f.calls, strings.Join(args, " "))
	if f.fail[args[0]+" "+unit] {
		return "", fmt.Errorf("systemctl %s failed", args[0])
	}
	now := len(args) == 3 && args[1] == "--now"
	switch args[0] {
	case "is-active":
		if f.active[unit] {
			return "active", nil
		}
		return "inactive", fmt.Errorf("inactive")
	case "is-enabled":
		if f.enabled[unit] {
			return "enabled", nil
		}
		return "disabled", fmt.Errorf("disabled")
	case "stop":
		f.stopLocked(unit)
	case "start":
		return "", f.startLocked(unit)
	case "disable":
		f.enabled[unit] = false
		if now {
			f.stopLocked(unit)
		}
	case "enable":
		f.enabled[unit] = true
		if now {
			return "", f.startLocked(unit)
		}
	}
	return "", nil
}

func (f *fakeSystemctl) state(unit string) (active, enabled bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.active[unit], f.enabled[unit]
}

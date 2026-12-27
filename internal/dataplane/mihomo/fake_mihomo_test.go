package mihomo

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/HengXin666/hx-pxy/internal/secret"
	"github.com/HengXin666/hx-pxy/internal/store"
)

// fakeMihomoEnv makes the test binary act as a Mihomo: `-v` prints a version,
// `-t` validates, `-d <dir> -f <config>` serves GET /version and
// GET /connections on <dir>/mihomo.sock until SIGTERM. It lets the ownership
// tests run where the real Mihomo is not installed, and lets them make the
// process non-dumpable the way setcap does to the real one.
const (
	fakeMihomoEnv            = "HX_PXY_FAKE_MIHOMO"
	fakeMihomoVersionEnv     = "HX_PXY_FAKE_MIHOMO_VERSION"
	fakeMihomoConnectionsEnv = "HX_PXY_FAKE_MIHOMO_CONNECTIONS"
	fakeMihomoNoDumpEnv      = "HX_PXY_FAKE_MIHOMO_NODUMP"
	// fakeMihomoSlowExitEnv names a file the fake touches on SIGTERM before
	// it takes 500 ms to exit, like a busy Mihomo closing many connections.
	fakeMihomoSlowExitEnv = "HX_PXY_FAKE_MIHOMO_SLOW_EXIT"
)

func TestMain(m *testing.M) {
	if os.Getenv(fakeMihomoEnv) == "1" {
		os.Exit(runFakeMihomo(os.Args[1:]))
	}
	os.Exit(m.Run())
}

func runFakeMihomo(args []string) int {
	directory := ""
	for index, arg := range args {
		switch arg {
		case "-v":
			fmt.Println(os.Getenv(fakeMihomoVersionEnv))
			return 0
		case "-t":
			return 0
		case "-d":
			if index+1 < len(args) {
				directory = args[index+1]
			}
		}
	}
	if directory == "" {
		return 2
	}
	if os.Getenv(fakeMihomoNoDumpEnv) == "1" {
		// A binary with file capabilities execs non-dumpable: /proc/<pid>/exe
		// and /proc/<pid>/fd become unreadable even to the same user.
		if err := unix.Prctl(unix.PR_SET_DUMPABLE, 0, 0, 0, 0); err != nil {
			return 3
		}
	}
	socket := filepath.Join(directory, "mihomo.sock")
	_ = os.Remove(socket)
	listener, err := net.Listen("unix", socket)
	if err != nil {
		return 4
	}
	connections, _ := strconv.Atoi(os.Getenv(fakeMihomoConnectionsEnv))
	mux := http.NewServeMux()
	mux.HandleFunc("/version", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{"version": os.Getenv(fakeMihomoVersionEnv)})
	})
	mux.HandleFunc("/connections", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"connections": make([]struct{}, connections)})
	})
	go func() { _ = http.Serve(listener, mux) }()
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGTERM, syscall.SIGINT)
	<-signals
	if marker := os.Getenv(fakeMihomoSlowExitEnv); marker != "" {
		_ = os.WriteFile(marker, nil, 0o600)
		time.Sleep(500 * time.Millisecond)
	}
	return 0
}

// fakeDataDir is one hx-pxyd data directory whose "mihomo" is the test binary.
type fakeDataDir struct {
	binary   string
	active   string
	compiler *Compiler
}

func newFakeDataDir(t *testing.T, version string) *fakeDataDir {
	t.Helper()
	directory := t.TempDir()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(directory, "bin", "mihomo")
	if err := os.MkdirAll(filepath.Dir(binary), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := copyFileAtomic(self, binary, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv(fakeMihomoEnv, "1")
	t.Setenv(fakeMihomoVersionEnv, version)
	database, err := store.Open(context.Background(), filepath.Join(directory, "state.db"))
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
	active := filepath.Join(directory, "runtime", "active.yaml")
	if err := os.MkdirAll(filepath.Dir(active), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(active, []byte("mode: rule\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return &fakeDataDir{binary: binary, active: active, compiler: compiler}
}

// startMihomo starts a Mihomo the way an earlier hx-pxyd did (own session,
// `-d <runtime> -f <active.yaml>`) and returns its pid; the test kills it at
// the end whoever owns it then. connections is what GET /connections reports.
func (d *fakeDataDir) startMihomo(t *testing.T, noDump bool, connections int) int {
	t.Helper()
	command := exec.Command(d.binary, "-d", filepath.Dir(d.active), "-f", d.active)
	command.Env = append(os.Environ(), fakeMihomoConnectionsEnv+"="+strconv.Itoa(connections))
	if noDump {
		command.Env = append(command.Env, fakeMihomoNoDumpEnv+"=1")
	}
	command.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	pid := command.Process.Pid
	// The test is the parent here (init is in production): reap it, so an
	// exited Mihomo does not linger as a zombie.
	go func() { _ = command.Wait() }()
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	socket := filepath.Join(filepath.Dir(d.active), "mihomo.sock")
	deadline := time.Now().Add(5 * time.Second)
	for {
		if info, err := os.Stat(socket); err == nil && info.Mode()&os.ModeSocket != 0 && d.answers(pid) {
			return pid
		}
		if time.Now().After(deadline) {
			t.Fatalf("fake Mihomo %d did not come up", pid)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// answers reports whether the controller socket is served by pid.
func (d *fakeDataDir) answers(pid int) bool {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	socket := filepath.Join(filepath.Dir(d.active), "mihomo.sock")
	transport := newControllerTransport(socket)
	defer transport.CloseIdleConnections()
	if controllerGet(ctx, &http.Client{Transport: transport}, "/version", nil) != nil {
		return false
	}
	// The socket path is shared; it is pid's once pid has (re)bound it,
	// which the fake does before serving.
	return processAlive(pid)
}

// writeRecord writes mihomo.pid naming pid as the last hx-pxyd's Mihomo.
func (d *fakeDataDir) writeRecord(t *testing.T, pid int, version string) {
	t.Helper()
	startTime, err := processStartTime(pid)
	if err != nil {
		t.Fatal(err)
	}
	content, err := json.Marshal(processRecord{
		PID: pid, StartTime: startTime, Binary: resolvedExecutable(d.binary), Version: version, Config: d.active,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(d.active), processRecordName), content, 0o600); err != nil {
		t.Fatal(err)
	}
}

// manager is the next hx-pxyd's Manager on this data directory; the test's
// cleanup closes it the way the tray 退出 does.
func (d *fakeDataDir) manager(t *testing.T, options ...ManagerOption) *Manager {
	t.Helper()
	manager, err := NewManager(d.compiler, d.binary, d.active, slog.New(slog.NewTextHandler(io.Discard, nil)), options...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { closeStoppingDataPlane(t, manager) })
	return manager
}

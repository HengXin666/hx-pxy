package clientprofile

import (
	"bytes"
	"context"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// takeoverProc is a fake /proc whose processes vanish when signalled.
type takeoverProc struct {
	t       *testing.T
	root    string
	mu      sync.Mutex
	signals []string
	// ignoreTERM: these pids survive SIGTERM.
	ignoreTERM map[int]bool
}

func newTakeoverProc(t *testing.T) *takeoverProc {
	return &takeoverProc{t: t, root: t.TempDir(), ignoreTERM: map[int]bool{}}
}

func (p *takeoverProc) add(pid int, comm string, uid int, state string) {
	directory := filepath.Join(p.root, strconv.Itoa(pid))
	if err := os.MkdirAll(directory, 0o755); err != nil {
		p.t.Fatal(err)
	}
	status := "Name:\t" + comm + "\nState:\t" + state + " (x)\nUid:\t" + strconv.Itoa(uid) + "\t" + strconv.Itoa(uid) + "\t0\t0\n"
	for name, content := range map[string]string{"comm": comm + "\n", "status": status} {
		if err := os.WriteFile(filepath.Join(directory, name), []byte(content), 0o644); err != nil {
			p.t.Fatal(err)
		}
	}
}

func (p *takeoverProc) signal(pid int, signal syscall.Signal) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.signals = append(p.signals, strconv.Itoa(pid)+":"+signal.String())
	if signal == syscall.SIGTERM && p.ignoreTERM[pid] {
		return nil
	}
	return os.RemoveAll(filepath.Join(p.root, strconv.Itoa(pid)))
}

// fakeVergeService serves clash-verge-service's socket and counts DELETE /clash/stop.
func fakeVergeService(t *testing.T, status int) (string, *int) {
	t.Helper()
	directory, err := os.MkdirTemp("", "vs")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(directory) })
	socket := filepath.Join(directory, "service.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	stops := 0
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete && r.URL.Path == "/clash/stop" {
			mu.Lock()
			stops++
			mu.Unlock()
			w.WriteHeader(status)
			return
		}
		http.NotFound(w, r)
	})}
	go server.Serve(listener)
	t.Cleanup(func() { server.Close() })
	return socket, &stops
}

func writeAutostart(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o640); err != nil {
		t.Fatal(err)
	}
	return path
}

func newTestTakeover(proc *takeoverProc, socket, autostart string) *VergeTakeover {
	return &VergeTakeover{ProcRoot: proc.root, UID: 1000, SelfPID: 1, Signal: proc.signal, ServiceSocket: socket,
		AutostartDir: autostart, StopTimeout: time.Second, GUIExitWait: 300 * time.Millisecond, ExitWait: 300 * time.Millisecond, ExitPoll: 10 * time.Millisecond}
}

func TestVergeTakeoverStopsGUIAndCoreAndHidesAutostart(t *testing.T) {
	proc := newTakeoverProc(t)
	proc.add(5089, "clash-verge", 1000, "S")
	proc.add(5090, "verge-mihomo", 1000, "S")
	proc.add(1638, "clash-verge-ser", 0, "S") // root service: asked over its socket
	proc.add(7025, "verge-mihomo", 0, "S")    // root core: stopped by the service
	proc.add(6000, "clash-verge", 1001, "S")  // another user's GUI
	proc.add(6001, "clash-verge", 1000, "Z")  // zombie
	proc.add(6002, "hx-pxyd", 1000, "S")
	socket, stops := fakeVergeService(t, http.StatusOK)
	autostart := t.TempDir()
	renamed := writeAutostart(t, autostart, "Clash Verge.desktop.disabled-by-hark",
		"[Desktop Entry]\nName=Clash Verge\nExec=clash-verge\n[Desktop Action x]\nHidden=false\n")
	byExec := writeAutostart(t, autostart, "cv.desktop", "[Desktop Entry]\nName=CV\nHidden=false\nExec=/usr/bin/clash-verge --hidden\n")
	other := "[Desktop Entry]\nName=HX-Pxy\nExec=/home/hx/Apps/HX-Pxy.AppImage --hidden\n"
	writeAutostart(t, autostart, "hx-pxy-client.desktop", other)

	result := newTestTakeover(proc, socket, autostart).Run(context.Background())

	if !reflect.DeepEqual(result.Stopped, []ForeignProcess{{PID: 5089, Comm: "clash-verge"}, {PID: 5090, Comm: "verge-mihomo"}}) || len(result.Killed) != 0 {
		t.Fatalf("stopped = %+v killed = %v", result.Stopped, result.Killed)
	}
	if !reflect.DeepEqual(proc.signals, []string{"5089:terminated", "5090:terminated"}) {
		t.Fatalf("signals = %v", proc.signals)
	}
	if !result.CoreStopped || *stops != 1 || len(result.Errors) != 0 {
		t.Fatalf("core stopped = %v stops = %d errors = %v", result.CoreStopped, *stops, result.Errors)
	}
	if !reflect.DeepEqual(result.Hidden, []string{renamed, byExec}) {
		t.Fatalf("hidden = %v", result.Hidden)
	}
	read := func(path string) string {
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(content)
	}
	if got := read(renamed); got != "[Desktop Entry]\nHidden=true\nName=Clash Verge\nExec=clash-verge\n[Desktop Action x]\nHidden=false\n" {
		t.Fatalf("renamed entry = %q", got)
	}
	if got := read(byExec); got != "[Desktop Entry]\nName=CV\nHidden=true\nExec=/usr/bin/clash-verge --hidden\n" {
		t.Fatalf("exec entry = %q", got)
	}
	if info, _ := os.Stat(byExec); info.Mode().Perm() != 0o640 {
		t.Fatalf("mode = %v", info.Mode())
	}
	if got := read(filepath.Join(autostart, "hx-pxy-client.desktop")); got != other {
		t.Fatalf("hx-pxy entry changed: %q", got)
	}

	// Idempotent: nothing left to stop or hide; the core stop is harmless.
	again := newTestTakeover(proc, socket, autostart).Run(context.Background())
	if len(again.Stopped) != 0 || len(again.Hidden) != 0 || len(again.Errors) != 0 || len(proc.signals) != 2 {
		t.Fatalf("second run = %+v signals = %v", again, proc.signals)
	}
	if entries, _ := os.ReadDir(autostart); len(entries) != 3 {
		t.Fatalf("autostart left temp files: %v", entries)
	}
}

func TestVergeTakeoverKillsAfterExitWait(t *testing.T) {
	proc := newTakeoverProc(t)
	proc.add(5089, "clash-verge", 1000, "S")
	proc.ignoreTERM[5089] = true
	result := newTestTakeover(proc, "", "").Run(context.Background())
	if len(result.Stopped) != 1 || !reflect.DeepEqual(result.Killed, []int{5089}) {
		t.Fatalf("result = %+v", result)
	}
	if !reflect.DeepEqual(proc.signals, []string{"5089:terminated", "5089:killed"}) {
		t.Fatalf("signals = %v", proc.signals)
	}
}

func TestVergeTakeoverToleratesServiceErrors(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "none.sock")
	for name, test := range map[string]struct {
		status               int
		socket               string
		needsOwner, hasError bool
	}{
		"missing socket": {socket: missing, hasError: true},
		// clash-verge-service 2.7+ answers 422 to a stop without its owner session.
		"needs owner 422": {status: http.StatusUnprocessableEntity, needsOwner: true},
		"needs owner 403": {status: http.StatusForbidden, needsOwner: true},
		"server error":    {status: http.StatusInternalServerError, hasError: true},
	} {
		t.Run(name, func(t *testing.T) {
			socket := test.socket
			if socket == "" {
				socket, _ = fakeVergeService(t, test.status)
			}
			proc := newTakeoverProc(t)
			proc.add(7025, "verge-mihomo", 0, "S") // the service's root core still runs
			result := newTestTakeover(proc, socket, filepath.Join(t.TempDir(), "no-autostart")).Run(context.Background())
			if result.CoreStopped || result.CoreNeedsOwner != test.needsOwner || (len(result.Errors) == 1) != test.hasError || len(result.Hidden) != 0 {
				t.Fatalf("result = %+v", result)
			}
		})
	}
}

// The GUI's own quit flow stopped the core: the service is not asked.
func TestVergeTakeoverSkipsServiceWithoutCore(t *testing.T) {
	proc := newTakeoverProc(t)
	proc.add(5089, "clash-verge", 1000, "S")
	socket, stops := fakeVergeService(t, http.StatusUnprocessableEntity)
	result := newTestTakeover(proc, socket, "").Run(context.Background())
	if *stops != 0 || result.CoreNeedsOwner || len(result.Errors) != 0 || len(result.Stopped) != 1 {
		t.Fatalf("stops = %d result = %+v", *stops, result)
	}
}

func TestVergeTakeoverAutostartErrors(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	autostart := t.TempDir()
	path := writeAutostart(t, autostart, "clash-verge.desktop", "[Desktop Entry]\nExec=clash-verge\n")
	if err := os.Chmod(autostart, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(autostart, 0o755) })
	hidden, errs := hideVergeAutostart(autostart)
	if len(hidden) != 0 || len(errs) != 1 {
		t.Fatalf("hidden = %v errs = %v", hidden, errs)
	}
	if content, _ := os.ReadFile(path); strings.Contains(string(content), "Hidden") {
		t.Fatalf("entry changed: %q", content)
	}
}

func TestSetDesktopHidden(t *testing.T) {
	cases := []struct{ in, out string }{
		{"[Desktop Entry]\nExec=x\n", "[Desktop Entry]\nHidden=true\nExec=x\n"},
		{"[Desktop Entry]", "[Desktop Entry]\nHidden=true\n"},
		{"[Desktop Entry]\nHidden = false\n", "[Desktop Entry]\nHidden=true\n"},
		{"# c\n[Desktop Entry]\nHidden=true\n", ""},
		{"Exec=clash-verge\n", ""},
	}
	for _, tc := range cases {
		got, changed := setDesktopHidden(tc.in)
		if tc.out == "" {
			if changed || got != tc.in {
				t.Fatalf("%q: changed to %q", tc.in, got)
			}
			continue
		}
		if !changed || got != tc.out {
			t.Fatalf("%q -> %q, want %q", tc.in, got, tc.out)
		}
	}
}

func TestNewVergeTakeoverEnv(t *testing.T) {
	t.Setenv(VergeTakeoverEnv, "off")
	if NewVergeTakeover() != nil || NewVergeDetector().Takeover != nil {
		t.Fatal("takeover not off")
	}
	t.Setenv(VergeTakeoverEnv, "")
	t.Setenv("XDG_CONFIG_HOME", "/x/cfg")
	takeover := NewVergeTakeover()
	if takeover == nil || takeover.AutostartDir != "/x/cfg/autostart" || takeover.ServiceSocket != VergeServiceSocket {
		t.Fatalf("takeover = %+v", takeover)
	}
}

func TestStartupInChosenDesktopRoleTakesOverVerge(t *testing.T) {
	proc := newTakeoverProc(t)
	proc.add(5089, "clash-verge", 1000, "S")
	proc.add(7025, "verge-mihomo", 0, "S") // the service's root core
	socket, stops := fakeVergeService(t, http.StatusOK)
	autostart := t.TempDir()
	entry := writeAutostart(t, autostart, "Clash Verge.desktop", "[Desktop Entry]\nExec=clash-verge\n")
	detector := &VergeDetector{Run: (&fakeSystemctl{enabled: "enabled", active: "active"}).run, ProcRoot: proc.root,
		Takeover: newTestTakeover(proc, socket, autostart)}
	var logs bytes.Buffer
	service, _, _ := newTestService(t, WithVergeDetector(detector), WithLogger(slog.New(slog.NewTextHandler(&logs, nil))))
	// The user switched to the desktop proxy earlier.
	if err := service.saveSettings(context.Background(), Settings{Mode: ModeRule, Role: RoleDesktop, RoleReason: RoleReasonUser}); err != nil {
		t.Fatal(err)
	}
	if err := service.Startup(context.Background()); err != nil {
		t.Fatal(err)
	}
	text := logs.String()
	wants := map[string]int{"Clash Verge is still installed/running": 1, "stopped Clash Verge processes": 1,
		"pids=5089:clash-verge": 2, "asked clash-verge-service to stop its core": 1, "hid Clash Verge autostart entry": 1,
		entry: 1, "level=WARN": 4, "killed_after_wait": 0}
	for want, count := range wants {
		if strings.Count(text, want) != count {
			t.Fatalf("log has %q not %d times:\n%s", want, count, text)
		}
	}
	if *stops != 1 {
		t.Fatalf("stops = %d", *stops)
	}
	// The cache was dropped: /status no longer reports the stopped GUI.
	status, err := service.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(status.ForeignProxy.Processes) != 1 || status.ForeignProxy.Processes[0].PID != 7025 {
		t.Fatalf("processes = %+v", status.ForeignProxy.Processes)
	}
}

func TestStartupWithoutVergeTakesNothing(t *testing.T) {
	proc := newTakeoverProc(t)
	socket, stops := fakeVergeService(t, http.StatusOK)
	detector := &VergeDetector{Run: (&fakeSystemctl{enabled: "not-found"}).run, ProcRoot: proc.root,
		Takeover: newTestTakeover(proc, socket, t.TempDir())}
	service, _, _ := newTestService(t, WithVergeDetector(detector))
	if err := service.Startup(context.Background()); err != nil {
		t.Fatal(err)
	}
	if *stops != 0 {
		t.Fatalf("stops = %d", *stops)
	}
}

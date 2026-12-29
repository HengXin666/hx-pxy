package clientprofile

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// VergeServiceSocket is where clash-verge-service (root) takes its GUI's
// requests: HTTP over a unix socket, POST /clash/start, DELETE /clash/stop.
const VergeServiceSocket = "/run/clash-verge-service/service.sock"

// VergeTakeoverEnv set to 0, off, false or no leaves Clash Verge alone: the
// daemon then only warns.
const VergeTakeoverEnv = "HX_PXY_VERGE_TAKEOVER"

const (
	vergeStopTimeout = 3 * time.Second
	// vergeGUIExitWait is how long the GUI gets after SIGTERM: on Linux it
	// runs its quit flow then (clash-verge-signal), resets its system proxy
	// and stops its core through clash-verge-service with its own owner
	// session, which hx-pxy does not have. A SIGKILL before that leaves the
	// core running with its TUN.
	vergeGUIExitWait    = 15 * time.Second
	vergeExitWait       = 3 * time.Second
	vergeExitPoll       = 100 * time.Millisecond
	maxAutostartBytes   = 64 << 10
	maxVergeAnswerBytes = 64 << 10
	maxStatusBytes      = 4 << 10
)

// vergeUserProcessNames are the Verge processes that run as the desktop
// user: the GUI, which restarts the core, and its sidecar core. The root
// service is asked over its socket instead.
var vergeUserProcessNames = append(append([]string{}, vergeGUINames...), vergeCoreNames...)

var (
	vergeGUINames  = []string{"clash-verge"}
	vergeCoreNames = []string{"verge-mihomo", "verge-mihomo-alpha"}
)

// VergeTakeover stops what is left of Clash Verge so it cannot open its TUN
// next to hx-pxy's. Every field is replaceable for tests.
type VergeTakeover struct {
	ProcRoot string
	// UID is whose processes are stopped; SelfPID is never stopped.
	UID     int
	SelfPID int
	Signal  func(pid int, signal syscall.Signal) error
	// ServiceSocket is clash-verge-service's socket; empty skips that step.
	ServiceSocket string
	// AutostartDir is $XDG_CONFIG_HOME/autostart; empty skips that step.
	AutostartDir string
	StopTimeout  time.Duration
	// GUIExitWait is how long the GUI gets to quit after SIGTERM; ExitWait
	// is the same for a sidecar core left behind.
	GUIExitWait time.Duration
	ExitWait    time.Duration
	ExitPoll    time.Duration
}

// VergeTakeoverResult is what one takeover did.
type VergeTakeoverResult struct {
	// Stopped got SIGTERM; Killed were still there after ExitWait and got SIGKILL.
	Stopped []ForeignProcess
	Killed  []int
	// CoreStopped: clash-verge-service answered DELETE /clash/stop with 2xx.
	CoreStopped bool
	// CoreNeedsOwner: a Verge core still ran after the GUI quit, and the
	// service refused to stop it without its owner session (401, 403, 422
	// from clash-verge-service 2.7+). Only Verge itself can stop it then.
	CoreNeedsOwner bool
	// Hidden are the autostart entries this run set Hidden=true in.
	Hidden []string
	Errors []error
}

// NewVergeTakeover acts on the real /proc, socket and autostart directory;
// nil when VergeTakeoverEnv turns it off.
func NewVergeTakeover() *VergeTakeover {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(VergeTakeoverEnv))) {
	case "0", "off", "false", "no":
		return nil
	}
	return &VergeTakeover{
		ProcRoot: "/proc", UID: os.Getuid(), SelfPID: os.Getpid(), Signal: syscall.Kill,
		ServiceSocket: VergeServiceSocket, AutostartDir: defaultAutostartDir(),
		StopTimeout: vergeStopTimeout, GUIExitWait: vergeGUIExitWait, ExitWait: vergeExitWait, ExitPoll: vergeExitPoll,
	}
}

func defaultAutostartDir() string {
	if base := os.Getenv("XDG_CONFIG_HOME"); filepath.IsAbs(base) {
		return filepath.Join(base, "autostart")
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, ".config", "autostart")
	}
	return ""
}

/*
客户端形态发现 Clash Verge 时接管: 停 GUI, 让服务停内核, 隐藏自启项
.agents/notes/implemented/bug-fix/2026-12-28-verge-takeover.md
*/
func (t *VergeTakeover) Run(ctx context.Context) VergeTakeoverResult {
	var result VergeTakeoverResult
	// The GUI first, alone: while it runs it starts the core again, and its
	// quit flow stops the core through the service, which needs the core
	// still there to stop.
	result.Stopped, result.Killed = t.stopUserProcesses(ctx, vergeGUINames, t.GUIExitWait)
	stopped, killed := t.stopUserProcesses(ctx, vergeCoreNames, t.ExitWait)
	result.Stopped, result.Killed = append(result.Stopped, stopped...), append(result.Killed, killed...)
	if t.ServiceSocket != "" && t.coreRunning() {
		err := t.stopServiceCore(ctx)
		var refused *serviceRefusal
		switch {
		case err == nil:
			result.CoreStopped = true
		case errors.As(err, &refused) && refused.needsOwner():
			result.CoreNeedsOwner = true
		default:
			result.Errors = append(result.Errors, err)
		}
	}
	if t.AutostartDir != "" {
		hidden, errs := hideVergeAutostart(t.AutostartDir)
		result.Hidden = hidden
		result.Errors = append(result.Errors, errs...)
	}
	return result
}

// coreRunning reports a Verge core of any user, the service's root one
// included, still alive.
func (t *VergeTakeover) coreRunning() bool {
	entries, err := os.ReadDir(t.ProcRoot)
	if t.ProcRoot == "" || err != nil {
		return false
	}
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid <= 0 {
			continue
		}
		comm, err := readComm(filepath.Join(t.ProcRoot, entry.Name(), "comm"))
		if err != nil || !matchesComm(comm, vergeCoreNames) {
			continue
		}
		if _, alive := t.processState(pid); alive {
			return true
		}
	}
	return false
}

// serviceRefusal is a non-2xx answer of clash-verge-service.
type serviceRefusal struct{ status int }

func (e *serviceRefusal) Error() string {
	return fmt.Sprintf("clash-verge-service DELETE /clash/stop: %d %s", e.status, http.StatusText(e.status))
}

// needsOwner: clash-verge-service 2.7+ only takes a stop from the owner
// session that started the core (journal 2026-12-29: 422 every time).
func (e *serviceRefusal) needsOwner() bool {
	switch e.status {
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusUnprocessableEntity:
		return true
	}
	return false
}

// userProcesses lists this UID's processes named names, never SelfPID.
func (t *VergeTakeover) userProcesses(names []string) []ForeignProcess {
	processes := make([]ForeignProcess, 0)
	entries, err := os.ReadDir(t.ProcRoot)
	if t.ProcRoot == "" || err != nil {
		return processes
	}
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid <= 0 || pid == t.SelfPID {
			continue
		}
		comm, err := readComm(filepath.Join(t.ProcRoot, entry.Name(), "comm"))
		if err != nil || !matchesComm(comm, names) {
			continue
		}
		if uid, alive := t.processState(pid); alive && uid == t.UID {
			processes = append(processes, ForeignProcess{PID: pid, Comm: comm})
		}
	}
	return processes
}

// processState reads the real UID from /proc/<pid>/status; a zombie or a
// vanished process is not alive.
func (t *VergeTakeover) processState(pid int) (int, bool) {
	file, err := os.Open(filepath.Join(t.ProcRoot, strconv.Itoa(pid), "status"))
	if err != nil {
		return -1, false
	}
	defer file.Close()
	content, err := io.ReadAll(io.LimitReader(file, maxStatusBytes))
	if err != nil {
		return -1, false
	}
	uid, alive := -1, true
	for _, line := range strings.Split(string(content), "\n") {
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		fields := strings.Fields(value)
		switch {
		case key == "State" && len(fields) > 0 && (fields[0] == "Z" || fields[0] == "X"):
			alive = false
		case key == "Uid" && len(fields) > 0:
			uid, _ = strconv.Atoi(fields[0])
		}
	}
	return uid, alive
}

// stopUserProcesses sends SIGTERM to this UID's processes named names,
// waits up to wait, then SIGKILLs the rest.
func (t *VergeTakeover) stopUserProcesses(ctx context.Context, names []string, wait time.Duration) ([]ForeignProcess, []int) {
	if t.Signal == nil {
		return nil, nil
	}
	found := t.userProcesses(names)
	stopped := make([]ForeignProcess, 0, len(found))
	for _, process := range found {
		if err := t.Signal(process.PID, syscall.SIGTERM); err == nil {
			stopped = append(stopped, process)
		}
	}
	if len(stopped) == 0 {
		return nil, nil
	}
	deadline := time.Now().Add(wait)
	poll := t.ExitPoll
	if poll <= 0 {
		poll = vergeExitPoll
	}
	for {
		alive := t.alive(stopped)
		if len(alive) == 0 {
			return stopped, nil
		}
		if !time.Now().Before(deadline) || ctx.Err() != nil {
			killed := make([]int, 0, len(alive))
			for _, pid := range alive {
				if err := t.Signal(pid, syscall.SIGKILL); err == nil {
					killed = append(killed, pid)
				}
			}
			return stopped, killed
		}
		select {
		case <-ctx.Done():
		case <-time.After(poll):
		}
	}
}

func (t *VergeTakeover) alive(processes []ForeignProcess) []int {
	pids := make([]int, 0)
	for _, process := range processes {
		if _, alive := t.processState(process.PID); alive {
			pids = append(pids, process.PID)
		}
	}
	return pids
}

// stopServiceCore asks clash-verge-service to stop its core, as the Verge
// GUI does when it quits.
func (t *VergeTakeover) stopServiceCore(ctx context.Context) error {
	timeout := t.StopTimeout
	if timeout <= 0 {
		timeout = vergeStopTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	transport := &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var dialer net.Dialer
		return dialer.DialContext(ctx, "unix", t.ServiceSocket)
	}}
	defer transport.CloseIdleConnections()
	request, err := http.NewRequestWithContext(ctx, http.MethodDelete, "http://clash-verge-service/clash/stop", nil)
	if err != nil {
		return err
	}
	response, err := (&http.Client{Transport: transport}).Do(request)
	if err != nil {
		return fmt.Errorf("clash-verge-service %s: %w", t.ServiceSocket, err)
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, maxVergeAnswerBytes))
	if response.StatusCode/100 != 2 {
		return &serviceRefusal{status: response.StatusCode}
	}
	return nil
}

// hideVergeAutostart sets Hidden=true in every entry of dir that names or
// runs Clash Verge, renamed ones such as *.desktop.disabled-* included: the
// systemd xdg-autostart generator launches those too. Hidden is what the
// XDG autostart spec, systemd and Plasma honor.
func hideVergeAutostart(dir string) ([]string, []error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, []error{err}
	}
	var hidden []string
	var errs []error
	for _, entry := range entries {
		if !entry.Type().IsRegular() {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		changed, err := hideVergeEntry(path, entry.Name())
		if err != nil {
			errs = append(errs, err)
		} else if changed {
			hidden = append(hidden, path)
		}
	}
	return hidden, errs
}

func hideVergeEntry(path, name string) (bool, error) {
	info, err := os.Stat(path)
	if err != nil || info.Size() > maxAutostartBytes {
		return false, nil
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return false, err
	}
	if !namesVerge(name) && !runsVerge(string(content)) {
		return false, nil
	}
	next, changed := setDesktopHidden(string(content))
	if !changed {
		return false, nil
	}
	return true, writeFileAtomic(path, []byte(next), info.Mode().Perm())
}

func namesVerge(text string) bool {
	text = strings.ToLower(text)
	return strings.Contains(text, "clash-verge") || strings.Contains(text, "clash verge") || strings.Contains(text, "clash_verge")
}

// runsVerge: an Exec= line of the [Desktop Entry] group names Clash Verge.
func runsVerge(content string) bool {
	group := ""
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			group = line
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if ok && group == "[Desktop Entry]" && strings.TrimSpace(key) == "Exec" && namesVerge(value) {
			return true
		}
	}
	return false
}

// setDesktopHidden rewrites or adds Hidden=true in [Desktop Entry]; a file
// without that group is left alone.
func setDesktopHidden(content string) (string, bool) {
	lines := strings.SplitAfter(content, "\n")
	header, end := -1, len(lines)
	for index, line := range lines {
		trimmed := strings.TrimSpace(line)
		if header < 0 && trimmed == "[Desktop Entry]" {
			header = index
		} else if header >= 0 && strings.HasPrefix(trimmed, "[") {
			end = index
			break
		}
	}
	if header < 0 {
		return content, false
	}
	for index := header + 1; index < end; index++ {
		key, value, ok := strings.Cut(strings.TrimSpace(lines[index]), "=")
		if !ok || strings.TrimSpace(key) != "Hidden" {
			continue
		}
		if strings.TrimSpace(value) == "true" {
			return content, false
		}
		lines[index] = "Hidden=true\n"
		return strings.Join(lines, ""), true
	}
	if !strings.HasSuffix(lines[header], "\n") {
		lines[header] += "\n"
	}
	lines[header] += "Hidden=true\n"
	return strings.Join(lines, ""), true
}

func writeFileAtomic(path string, content []byte, mode fs.FileMode) error {
	temporary, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".hx-pxy-*")
	if err != nil {
		return err
	}
	name := temporary.Name()
	defer os.Remove(name)
	if _, err := temporary.Write(content); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Chmod(mode); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}

func matchesComm(comm string, names []string) bool {
	for _, name := range names {
		if len(name) > commMaxLength {
			name = name[:commMaxLength]
		}
		if comm == name {
			return true
		}
	}
	return false
}

/*
takeOverVerge runs the takeover in the desktop proxy role the user chose
(Settings.RoleReason user) only; the service role, and a desktop role that
was only a default, never touch Clash Verge. It logs each thing it did at
WARN and then drops the detector cache so /status sees the result.
*/
func (s *Service) takeOverVerge(ctx context.Context, found ForeignProxy, settings Settings) {
	if settings.Role != RoleDesktop || settings.RoleReason != RoleReasonUser {
		return
	}
	if s.vergeDetector == nil || s.vergeDetector.Takeover == nil || !found.verge() {
		return
	}
	result := s.vergeDetector.Takeover.Run(ctx)
	logger := s.logger.With("component", "clientprofile")
	if len(result.Stopped) > 0 {
		attributes := []any{"pids", ForeignProxy{Processes: result.Stopped}.pidList()}
		if len(result.Killed) > 0 {
			attributes = append(attributes, "killed_after_wait", fmt.Sprint(result.Killed))
		}
		logger.Warn("stopped Clash Verge processes so they cannot restart its TUN core", attributes...)
	}
	if result.CoreStopped {
		logger.Warn("asked clash-verge-service to stop its core", "socket", s.vergeDetector.Takeover.ServiceSocket)
	}
	if result.CoreNeedsOwner {
		logger.Warn("Clash Verge's core still runs and clash-verge-service only stops it for Verge itself; quit Verge from its tray or turn off its service mode",
			"socket", s.vergeDetector.Takeover.ServiceSocket)
	}
	for _, path := range result.Hidden {
		logger.Warn("hid Clash Verge autostart entry (Hidden=true)", "path", path)
	}
	for _, err := range result.Errors {
		logger.Warn("Clash Verge takeover step failed", "error", err)
	}
	s.vergeDetector.invalidate()
}

func (d *VergeDetector) invalidate() {
	d.mu.Lock()
	d.valid = false
	d.mu.Unlock()
}

package clientprofile

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// VergeServiceUnit is the system unit Clash Verge Rev installs to run its
// core as root; it starts at boot, before hx-pxy.
const VergeServiceUnit = "clash-verge-service.service"

// VergeTUNName is the TUN device Verge's Mihomo opens by default.
const VergeTUNName = "Meta"

// commMaxLength is how much of a process name /proc/<pid>/comm keeps
// (TASK_COMM_LEN 16 minus the terminator).
const commMaxLength = 15

const (
	vergeCommandTimeout = 2 * time.Second
	vergeDetectTTL      = 10 * time.Second
	maxCommBytes        = 64
)

// vergeProcessNames are the Verge processes that hold ports or the TUN.
var vergeProcessNames = []string{"verge-mihomo", "verge-mihomo-alpha", "clash-verge", "clash-verge-service"}

// ForeignProxy is what is left of Clash Verge on this host (CLIENT_API §3.1
// foreignProxy). Detection is read only; stopping it is VergeTakeover's job.
type ForeignProxy struct {
	// Service is the Verge system unit; nil when it is not installed or
	// systemctl is missing.
	Service   *ForeignService  `json:"service,omitempty"`
	Processes []ForeignProcess `json:"processes"`
	// TUN lists the foreign TUN devices taken to be Verge's: one named Meta,
	// or every foreign TUN once a Verge unit or process is found.
	TUN []string `json:"tun"`
}

// ForeignService is the state of the Verge system unit.
type ForeignService struct {
	Name string `json:"name"`
	// Enabled: the unit starts at boot (is-enabled enabled, enabled-runtime,
	// alias, indirect or generated).
	Enabled bool `json:"enabled"`
	// Active: the unit runs now (is-active active, activating or reloading).
	Active bool `json:"active"`
	// UnitFileState and ActiveState are what systemctl printed.
	UnitFileState string `json:"unitFileState"`
	ActiveState   string `json:"activeState"`
}

// ForeignProcess is one running Verge process; Comm is /proc/<pid>/comm,
// cut to 15 characters by the kernel.
type ForeignProcess struct {
	PID  int    `json:"pid"`
	Comm string `json:"comm"`
}

// Found reports whether anything of Verge is on this host.
func (f ForeignProxy) Found() bool {
	return f.Service != nil || len(f.Processes) > 0 || len(f.TUN) > 0
}

// verge reports whether a Verge unit or process was found, which makes
// every foreign TUN count as Verge's.
func (f ForeignProxy) verge() bool { return f.Service != nil || len(f.Processes) > 0 }

// CommandRunner runs a command and returns its stdout; a non-zero exit
// still returns what it printed, with the error.
type CommandRunner func(ctx context.Context, name string, args ...string) ([]byte, error)

func execCommandRunner(ctx context.Context, name string, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, name, args...).Output()
}

// VergeDetector finds the Verge unit and processes. Results are cached for
// TTL, since GET /status is polled and each detection runs systemctl twice.
type VergeDetector struct {
	// Run runs systemctl; ProcRoot is where /proc is. Both are fields so
	// tests use fakes.
	Run      CommandRunner
	ProcRoot string
	Timeout  time.Duration
	TTL      time.Duration
	Now      func() time.Time
	// Takeover, when set, runs in the desktop proxy role only: at startup
	// and when the user switches to it (role.go).
	Takeover *VergeTakeover
	// Directory is Clash Verge's data directory, read for the ports it
	// takes; empty is ~/DefaultVergeDirectory.
	Directory string

	mu       sync.Mutex
	cached   ForeignProxy
	cachedAt time.Time
	valid    bool
}

// NewVergeDetector detects through the real systemctl and /proc and takes
// over from Verge unless VergeTakeoverEnv turns that off.
func NewVergeDetector() *VergeDetector {
	return &VergeDetector{Run: execCommandRunner, ProcRoot: "/proc", Timeout: vergeCommandTimeout, TTL: vergeDetectTTL, Now: time.Now,
		Takeover: NewVergeTakeover()}
}

// Detect returns the Verge unit and processes; TUN is left empty, the
// service fills it from the data plane's foreign TUN list. A failure reading
// either source reads as nothing found there, never as an error.
func (d *VergeDetector) Detect(ctx context.Context) ForeignProxy {
	now := time.Now
	if d.Now != nil {
		now = d.Now
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.valid && d.TTL > 0 && now().Sub(d.cachedAt) < d.TTL {
		return d.cached.clone()
	}
	result := ForeignProxy{Service: d.detectService(ctx), Processes: d.detectProcesses(), TUN: []string{}}
	d.cached, d.cachedAt, d.valid = result, now(), true
	return result.clone()
}

func (d *VergeDetector) detectService(ctx context.Context) *ForeignService {
	if d.Run == nil {
		return nil
	}
	fileState, err := d.systemctl(ctx, "is-enabled", VergeServiceUnit)
	if isMissingCommand(err) || fileState == "" || fileState == "not-found" {
		return nil
	}
	service := &ForeignService{Name: VergeServiceUnit, UnitFileState: fileState}
	switch fileState {
	case "enabled", "enabled-runtime", "alias", "indirect", "generated":
		service.Enabled = true
	}
	service.ActiveState, _ = d.systemctl(ctx, "is-active", VergeServiceUnit)
	switch service.ActiveState {
	case "active", "activating", "reloading":
		service.Active = true
	}
	return service
}

// systemctl returns the first line of stdout; is-enabled and is-active
// exit non-zero for disabled or inactive units but still print the state.
func (d *VergeDetector) systemctl(ctx context.Context, verb, unit string) (string, error) {
	timeout := d.Timeout
	if timeout <= 0 {
		timeout = vergeCommandTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	output, err := d.Run(ctx, "systemctl", verb, unit)
	line, _, _ := strings.Cut(strings.TrimSpace(string(output)), "\n")
	return strings.TrimSpace(line), err
}

func isMissingCommand(err error) bool {
	var execErr *exec.Error
	return errors.Is(err, exec.ErrNotFound) || errors.As(err, &execErr)
}

// detectProcesses scans <ProcRoot>/<pid>/comm; entries that vanish or
// cannot be read are skipped. No /proc (not Linux) finds nothing.
func (d *VergeDetector) detectProcesses() []ForeignProcess {
	processes := make([]ForeignProcess, 0)
	if d.ProcRoot == "" {
		return processes
	}
	entries, err := os.ReadDir(d.ProcRoot)
	if err != nil {
		return processes
	}
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid <= 0 {
			continue
		}
		comm, err := readComm(filepath.Join(d.ProcRoot, entry.Name(), "comm"))
		if err != nil || !isVergeComm(comm) {
			continue
		}
		processes = append(processes, ForeignProcess{PID: pid, Comm: comm})
	}
	sort.Slice(processes, func(i, j int) bool { return processes[i].PID < processes[j].PID })
	return processes
}

func readComm(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	content, err := io.ReadAll(io.LimitReader(file, maxCommBytes))
	if err != nil {
		return "", err
	}
	return strings.TrimRight(string(content), "\n"), nil
}

// isVergeComm compares against the names as the kernel cuts them.
func isVergeComm(comm string) bool { return matchesComm(comm, vergeProcessNames) }

// withTUN fills TUN from the data plane's foreign TUN devices.
func (f ForeignProxy) withTUN(foreign []string) ForeignProxy {
	f.TUN = make([]string, 0)
	for _, name := range foreign {
		if name == VergeTUNName || f.verge() {
			f.TUN = append(f.TUN, name)
		}
	}
	return f
}

func (f ForeignProxy) clone() ForeignProxy {
	out := ForeignProxy{Processes: append(make([]ForeignProcess, 0, len(f.Processes)), f.Processes...), TUN: append(make([]string, 0, len(f.TUN)), f.TUN...)}
	if f.Service != nil {
		service := *f.Service
		out.Service = &service
	}
	return out
}

// pidList renders processes as "pid:comm" for the startup warning.
func (f ForeignProxy) pidList() string {
	parts := make([]string, 0, len(f.Processes))
	for _, process := range f.Processes {
		parts = append(parts, strconv.Itoa(process.PID)+":"+process.Comm)
	}
	return strings.Join(parts, ",")
}

// detectForeignProxy is Status.ForeignProxy: the detector's unit and
// processes plus the Verge TUNs among the data plane's foreign TUNs.
func (s *Service) detectForeignProxy(ctx context.Context, foreignTUN []string) ForeignProxy {
	result := ForeignProxy{Processes: []ForeignProcess{}, TUN: []string{}}
	if s.vergeDetector != nil {
		result = s.vergeDetector.Detect(ctx)
	}
	return result.withTUN(foreignTUN)
}

// warnForeignProxy logs once at startup what is there of Clash Verge: a
// warning in the desktop proxy role, which takes it over next; a note in
// the service role, which runs beside it.
func (s *Service) warnForeignProxy(found ForeignProxy, settings Settings) {
	if s.vergeDetector == nil || !found.Found() {
		return
	}
	attributes := []any{"component", "clientprofile", "pids", found.pidList(), "tun", strings.Join(found.TUN, ","), "role", settings.Role}
	if found.Service != nil {
		attributes = append(attributes, "service", found.Service.Name,
			"enabled", found.Service.UnitFileState, "active", found.Service.ActiveState)
	}
	if !settings.desktop() {
		s.logger.Info("Clash Verge runs here; the service role leaves it alone", attributes...)
		return
	}
	s.logger.Warn("Clash Verge is still installed/running; it can take ports and the TUN at boot", attributes...)
}

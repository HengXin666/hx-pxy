// Package sysproxy points the Linux desktop at the client mixed port and puts
// back what was there before. Every change is preceded by a restore record,
// so a crash never leaves the desktop pointing at a proxy that is gone.
//
// and docs/CLIENT_API.md §6.
package sysproxy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Desktops (CLIENT_API §3.1 systemProxy.desktop).
const (
	DesktopKDE   = "kde"
	DesktopGNOME = "gnome"
	DesktopEnv   = "env"
)

// DefaultBypass is what the desktop proxy never handles.
var DefaultBypass = []string{"localhost", "127.0.0.0/8", "::1"}

// Runner runs one desktop settings command; tests use a fake.
type Runner interface {
	Run(ctx context.Context, name string, args ...string) (string, error)
	Available(name string) bool
}

// ExecRunner runs commands directly, without a shell.
type ExecRunner struct{}

const commandTimeout = 5 * time.Second

/*
客户端形态后端: Clash profile 合并进 hx-pxy 自己的数据面文档
.agents/notes/implemented/architecture/2026-12-19-client-profile-backend.md
*/
func (ExecRunner) Run(ctx context.Context, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()
	command := exec.CommandContext(ctx, name, args...)
	command.Env = sessionEnvironment(os.Environ(), os.Getuid(), pathExists)
	output, err := command.Output()
	if err != nil {
		return "", fmt.Errorf("%s: %w", name, err)
	}
	return strings.TrimSpace(string(output)), nil
}

func (ExecRunner) Available(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

// Config locates the state and environment files and the desktop.
type Config struct {
	// StateDirectory holds restore.json: $XDG_STATE_HOME/hx-pxy.
	StateDirectory string
	// EnvironmentFile is ~/.config/environment.d/90-hx-pxy.conf.
	EnvironmentFile string
	// CurrentDesktop is $XDG_CURRENT_DESKTOP.
	CurrentDesktop string
	Bypass         []string
	Runner         Runner
	// Now is the clock of the read-back cache (readback.go); nil is time.Now.
	Now func() time.Time
	// Logger receives the line about a local proxy left out of the
	// restore record; nil discards it.
	Logger *slog.Logger
}

// DefaultConfig reads the XDG locations of the current user.
func DefaultConfig() (Config, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return Config{}, fmt.Errorf("resolve home directory: %w", err)
	}
	state := os.Getenv("XDG_STATE_HOME")
	if !filepath.IsAbs(state) {
		state = filepath.Join(home, ".local", "state")
	}
	configHome := os.Getenv("XDG_CONFIG_HOME")
	if !filepath.IsAbs(configHome) {
		configHome = filepath.Join(home, ".config")
	}
	return Config{
		StateDirectory:  filepath.Join(state, "hx-pxy"),
		EnvironmentFile: filepath.Join(configHome, "environment.d", "90-hx-pxy.conf"),
		CurrentDesktop:  os.Getenv("XDG_CURRENT_DESKTOP"),
		Runner:          ExecRunner{},
	}, nil
}

// WithLogger returns the config with its logger set.
func (c Config) WithLogger(logger *slog.Logger) Config {
	c.Logger = logger
	return c
}

// Service applies and restores the system proxy. Calls are serialized.
type Service struct {
	config  Config
	desktop string
	mu      sync.Mutex
	// readBack is the last ReadAll answer (readback.go); guarded by mu.
	readBack readBack
	// present is the backends this machine has (backend.go); guarded by mu.
	present []backend
}

func (s *Service) now() time.Time {
	if s.config.Now != nil {
		return s.config.Now()
	}
	return time.Now()
}

func New(config Config) (*Service, error) {
	if config.StateDirectory == "" || config.EnvironmentFile == "" || config.Runner == nil {
		return nil, errors.New("sysproxy state directory, environment file and runner are required")
	}
	if len(config.Bypass) == 0 {
		config.Bypass = append([]string(nil), DefaultBypass...)
	}
	if config.Logger == nil {
		config.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return &Service{config: config, desktop: detectDesktop(config.CurrentDesktop, config.Runner)}, nil
}

func detectDesktop(current string, runner Runner) string {
	for _, part := range strings.Split(strings.ToUpper(current), ":") {
		switch part {
		case "KDE":
			if runner.Available("kwriteconfig6") {
				return DesktopKDE
			}
		case "GNOME", "UNITY", "CINNAMON", "BUDGIE", "PANTHEON":
			if runner.Available("gsettings") {
				return DesktopGNOME
			}
		}
	}
	// A daemon started outside the graphical session (systemd user unit
	// without the imported environment) has no XDG_CURRENT_DESKTOP: fall
	// back to the running shell process.
	if current == "" {
		switch {
		case processRunning("plasmashell") && runner.Available("kwriteconfig6"):
			return DesktopKDE
		case processRunning("gnome-shell") && runner.Available("gsettings"):
			return DesktopGNOME
		}
	}
	return DesktopEnv
}

// processRunning reports a process whose comm is name, from /proc.
func processRunning(name string) bool {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if !entry.IsDir() || entry.Name()[0] < '0' || entry.Name()[0] > '9' {
			continue
		}
		comm, err := os.ReadFile(filepath.Join("/proc", entry.Name(), "comm"))
		if err == nil && strings.TrimSpace(string(comm)) == name {
			return true
		}
	}
	return false
}

func (s *Service) Desktop() string  { return s.desktop }
func (s *Service) Bypass() []string { return append([]string(nil), s.config.Bypass...) }

// Pending reports a restore record on disk: the desktop currently carries
// values this service wrote.
func (s *Service) Pending() bool {
	_, err := os.Stat(s.restorePath())
	return err == nil
}

func (s *Service) restorePath() string { return filepath.Join(s.config.StateDirectory, "restore.json") }

// restoreRecord is what each backend held before Enable (version 2:
// Backends by name). Version 1 kept one desktop (Desktop with KDE or
// GNOME) and the environment file; readRecord turns it into version 2.
type restoreRecord struct {
	Version     int                          `json:"version"`
	Backends    map[string]map[string]string `json:"backends,omitempty"`
	Desktop     string                       `json:"desktop,omitempty"`
	KDE         map[string]string            `json:"kde,omitempty"`
	GNOME       map[string]string            `json:"gnome,omitempty"`
	EnvExisted  bool                         `json:"envExisted,omitempty"`
	EnvContents string                       `json:"envContents,omitempty"`
}

// backendOrder is the order Enable writes and Disable restores in.
var backendOrder = []string{BackendKDE, BackendGSettings, BackendEnv}

// Enable snapshots every present backend the restore record does not hold
// yet (a first Enable, or a record from a version that wrote fewer
// backends), then points all present backends at host:port.
func (s *Service) Enable(ctx context.Context, host string, port int) error {
	if strings.TrimSpace(host) == "" || port <= 0 || port > 65535 {
		return fmt.Errorf("invalid system proxy address %s:%d", host, port)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.readBack = readBack{}
	record, err := s.readRecord()
	if errors.Is(err, os.ErrNotExist) {
		record, err = restoreRecord{Version: 2, Backends: map[string]map[string]string{}}, nil
	}
	if err != nil {
		return err
	}
	present := s.presentBackends(ctx)
	captured := false
	for _, candidate := range present {
		if _, held := record.Backends[candidate.name()]; held {
			continue
		}
		values, err := candidate.read(ctx)
		if err != nil {
			return err
		}
		// A loopback proxy now is another client's (Verge's 7897) or a
		// stale one of ours: either is a dead port once hx-pxy turns the
		// proxy off, so the record keeps "no proxy" instead.
		if host, oldPort, dropped := candidate.dropLocal(values); dropped {
			s.config.Logger.Warn("system proxy restore record treats a local proxy as unset",
				"component", "sysproxy", "backend", candidate.name(), "proxy", describeLocal(host, oldPort, port))
		}
		record.Backends[candidate.name()] = values
		captured = true
	}
	if captured {
		if err := s.writeRecord(record); err != nil {
			return err
		}
	}
	var failed []error
	for _, candidate := range present {
		if err := candidate.write(ctx, candidate.proxyValues(host, port, s.config.Bypass)); err != nil {
			failed = append(failed, err)
		}
	}
	return errors.Join(failed...)
}

// Disable writes back what the restore record holds and removes it. With no
// record there is nothing of ours to undo. Every backend is tried; when one
// fails the record stays for the next Disable (the daemon restores at
// startup).
func (s *Service) Disable(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.readBack = readBack{}
	record, err := s.readRecord()
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	present := map[string]bool{}
	for _, candidate := range s.presentBackends(ctx) {
		present[candidate.name()] = true
	}
	var failed []error
	for _, name := range backendOrder {
		values, held := record.Backends[name]
		if !held {
			continue
		}
		if !present[name] {
			// Its tool is gone, and with it every reader of the store.
			s.config.Logger.Warn("system proxy backend no longer present; not restored",
				"component", "sysproxy", "backend", name)
			continue
		}
		if err := s.backendNamed(name).write(ctx, values); err != nil {
			failed = append(failed, err)
		}
	}
	if len(failed) > 0 {
		return errors.Join(failed...)
	}
	if err := os.Remove(s.restorePath()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove restore record: %w", err)
	}
	return nil
}

func (s *Service) readRecord() (restoreRecord, error) {
	raw, err := os.ReadFile(s.restorePath())
	if err != nil {
		return restoreRecord{}, err
	}
	var record restoreRecord
	if err := json.Unmarshal(raw, &record); err != nil {
		return restoreRecord{}, fmt.Errorf("decode restore record: %w", err)
	}
	if record.Version < 2 {
		record = upgradeRecord(record)
	}
	if record.Backends == nil {
		record.Backends = map[string]map[string]string{}
	}
	return record, nil
}

// upgradeRecord turns a version 1 record into version 2.
func upgradeRecord(old restoreRecord) restoreRecord {
	record := restoreRecord{Version: 2, Backends: map[string]map[string]string{}}
	switch {
	case old.Desktop == DesktopKDE && old.KDE != nil:
		record.Backends[BackendKDE] = old.KDE
	case old.Desktop == DesktopGNOME && old.GNOME != nil:
		record.Backends[BackendGSettings] = old.GNOME
	}
	existed := ""
	if old.EnvExisted {
		existed = "true"
	}
	record.Backends[BackendEnv] = map[string]string{envExistedKey: existed, envContentsKey: old.EnvContents}
	return record
}

func (s *Service) writeRecord(record restoreRecord) error {
	if err := os.MkdirAll(s.config.StateDirectory, 0o700); err != nil {
		return fmt.Errorf("create state directory: %w", err)
	}
	encoded, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return fmt.Errorf("encode restore record: %w", err)
	}
	return writeFileAtomic(s.restorePath(), append(encoded, '\n'), 0o600)
}

func writeFileAtomic(path string, contents []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create directory for %s: %w", filepath.Base(path), err)
	}
	temporary, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return fmt.Errorf("create temporary %s: %w", filepath.Base(path), err)
	}
	name := temporary.Name()
	defer os.Remove(name)
	if _, err := temporary.Write(contents); err != nil {
		_ = temporary.Close()
		return fmt.Errorf("write %s: %w", filepath.Base(path), err)
	}
	if err := temporary.Chmod(mode); err != nil {
		_ = temporary.Close()
		return fmt.Errorf("chmod %s: %w", filepath.Base(path), err)
	}
	if err := temporary.Close(); err != nil {
		return fmt.Errorf("close %s: %w", filepath.Base(path), err)
	}
	if err := os.Rename(name, path); err != nil {
		return fmt.Errorf("publish %s: %w", filepath.Base(path), err)
	}
	return nil
}

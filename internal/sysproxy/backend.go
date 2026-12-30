package sysproxy

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Backends: one store of proxy settings with its own readers. A desktop
// session usually has more than one: a KDE session has kioslaverc for KDE
// applications and GSettings for Firefox, Chromium and GTK applications.
const (
	BackendKDE       = "kde"
	BackendGSettings = "gsettings"
	BackendEnv       = "env"
)

// Modes of a BackendValue.
const (
	ModeNone   = "none"
	ModeManual = "manual"
	ModeAuto   = "auto"
	ModeOther  = "other"
)

// BackendValue is what one backend holds now. Host and Port are the HTTP
// proxy while Mode is manual. Error is a read that failed; the other fields
// are then empty.
type BackendValue struct {
	Name   string `json:"name"`
	Mode   string `json:"mode"`
	Host   string `json:"host"`
	Port   int    `json:"port"`
	Source string `json:"source"`
	Error  string `json:"error,omitempty"`
}

// PointsAt reports a manual proxy at host:port.
func (v BackendValue) PointsAt(host string, port int) bool {
	return v.Error == "" && v.Mode == ModeManual && v.Host == host && v.Port == port
}

// backend reads and writes one store. Values are the store's own keys, kept
// verbatim in the restore record.
type backend interface {
	name() string
	source() string
	present(ctx context.Context) bool
	read(ctx context.Context) (map[string]string, error)
	write(ctx context.Context, values map[string]string) error
	proxyValues(host string, port int, bypass []string) map[string]string
	value(values map[string]string) BackendValue
	// dropLocal turns a loopback proxy in values off, in place.
	dropLocal(values map[string]string) (host string, port int, dropped bool)
}

/*
系统代理通用后端: 写入并还原本机存在的全部后端
.agents/notes/implemented/bug-fix/2026-12-30-sysproxy-all-backends.md
*/
func (s *Service) allBackends() []backend {
	return []backend{
		kdeBackend{runner: s.config.Runner, logger: s.config.Logger},
		gsettingsBackend{runner: s.config.Runner},
		envBackend{path: s.config.EnvironmentFile},
	}
}

func (s *Service) backendNamed(name string) backend {
	for _, candidate := range s.allBackends() {
		if candidate.name() == name {
			return candidate
		}
	}
	return nil
}

// presentBackends probes once per service: the tools and schemas a
// backend needs do not come and go while the daemon runs. Callers hold mu.
func (s *Service) presentBackends(ctx context.Context) []backend {
	if s.present == nil {
		s.present = []backend{}
		for _, candidate := range s.allBackends() {
			if candidate.present(ctx) {
				s.present = append(s.present, candidate)
			}
		}
	}
	return s.present
}

// ReadAll reads every backend present on this machine, in a fixed order
// (kde, gsettings, env). A failed read is a value with Error set. The answer
// is cached for readBackTTL; Enable and Disable drop it.
func (s *Service) ReadAll(ctx context.Context) []BackendValue {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]BackendValue(nil), s.readAll(ctx)...)
}

func (s *Service) readAll(ctx context.Context) []BackendValue {
	now := s.now()
	if !s.readBack.at.IsZero() && now.Sub(s.readBack.at) < readBackTTL {
		return s.readBack.values
	}
	present := s.presentBackends(ctx)
	values := make([]BackendValue, 0, len(present))
	for _, candidate := range present {
		raw, err := candidate.read(ctx)
		if err != nil {
			values = append(values, BackendValue{Name: candidate.name(), Source: candidate.source(), Error: err.Error()})
			continue
		}
		values = append(values, candidate.value(raw))
	}
	s.readBack = readBack{at: now, values: values}
	return values
}

// sessionEnvironment adds the user's session bus to a daemon environment
// that lacks it: a systemd user unit started before the graphical session
// imported its environment has neither DBUS_SESSION_BUS_ADDRESS nor
// XDG_RUNTIME_DIR, and gsettings then writes to a memory backend.
func sessionEnvironment(environ []string, uid int, exists func(string) bool) []string {
	runtime := ""
	for _, entry := range environ {
		if value, found := strings.CutPrefix(entry, "DBUS_SESSION_BUS_ADDRESS="); found && value != "" {
			return environ
		}
		if value, found := strings.CutPrefix(entry, "XDG_RUNTIME_DIR="); found {
			runtime = value
		}
	}
	out := append([]string(nil), environ...)
	if runtime == "" {
		runtime = filepath.Join("/run/user", strconv.Itoa(uid))
		if !exists(runtime) {
			return environ
		}
		out = append(out, "XDG_RUNTIME_DIR="+runtime)
	}
	if bus := filepath.Join(runtime, "bus"); exists(bus) {
		out = append(out, "DBUS_SESSION_BUS_ADDRESS=unix:path="+bus)
	}
	return out
}

func pathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

//go:build linux

package envrepair

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// maxReadBytes bounds every file the adapter reads.
const maxReadBytes = 256 << 10

// LinuxSystem is the real machine. Proxies may be nil (no desktop proxy
// stores); Daemon says what hx-pxyd itself runs.
type LinuxSystem struct {
	Proxies        ProxyStores
	Daemon         func(ctx context.Context) Daemon
	EnvironmentDir string
	ProcRoot       string
	SysNetRoot     string
	ResolvConfPath string
	// GitConfigPaths are the git config files whose proxy keys are read.
	GitConfigPaths []string
}

// NewLinuxSystem reads the current user's XDG directories.
func NewLinuxSystem(proxies ProxyStores, daemon func(ctx context.Context) Daemon) *LinuxSystem {
	home, _ := os.UserHomeDir()
	configHome := os.Getenv("XDG_CONFIG_HOME")
	if !filepath.IsAbs(configHome) {
		configHome = filepath.Join(home, ".config")
	}
	return &LinuxSystem{
		Proxies: proxies, Daemon: daemon,
		EnvironmentDir: filepath.Join(configHome, "environment.d"),
		ProcRoot:       "/proc", SysNetRoot: "/sys/class/net", ResolvConfPath: "/etc/resolv.conf",
		GitConfigPaths: []string{filepath.Join(home, ".gitconfig"), filepath.Join(configHome, "git", "config")},
	}
}

// Facts reads the machine; a source that cannot be read is left empty
// rather than failing the whole read, except the ip rules and routes,
// which the plan depends on and which need no privilege to list.
func (s *LinuxSystem) Facts(ctx context.Context) (Facts, error) {
	facts := s.ProxyFacts(ctx)
	var err error
	if facts.Rules, err = listRules(ctx); err != nil {
		return Facts{}, fmt.Errorf("list ip rules: %w", err)
	}
	if facts.TableRoutes, err = countRoutes(ctx); err != nil {
		return Facts{}, fmt.Errorf("list routes: %w", err)
	}
	facts.TUNLinks = tunLinks(s.SysNetRoot)
	facts.Processes = readProcesses(s.ProcRoot)
	facts.ResolvConf, _ = readBounded(s.ResolvConfPath)
	return facts, nil
}

// ProxyFacts is the part of Facts ProxyStates needs: the daemon, the proxy
// stores, environment.d, the git configs and the listening ports.
func (s *LinuxSystem) ProxyFacts(ctx context.Context) Facts {
	facts := Facts{}
	if s.Daemon != nil {
		facts.Daemon = s.Daemon(ctx)
	}
	if s.Proxies != nil {
		facts.ProxyBackends = s.Proxies.ReadAll(ctx)
	}
	facts.EnvironmentFiles = readDir(s.EnvironmentDir, ".conf")
	facts.Listening = listeningPorts(s.ProcRoot)
	for _, path := range s.GitConfigPaths {
		if !filepath.IsAbs(path) {
			continue
		}
		if content, err := readBounded(path); err == nil {
			facts.GitConfigs = append(facts.GitConfigs, File{Path: path, Content: content})
		}
	}
	return facts
}

func readBounded(path string) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return io.ReadAll(io.LimitReader(file, maxReadBytes))
}

func readDir(dir, suffix string) []File {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var files []File
	for _, entry := range entries {
		if !entry.Type().IsRegular() || !strings.HasSuffix(entry.Name(), suffix) {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		if content, err := readBounded(path); err == nil {
			files = append(files, File{Path: path, Content: content})
		}
	}
	return files
}

func tunLinks(root string) []string {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var links []string
	for _, entry := range entries {
		if _, err := os.Stat(filepath.Join(root, entry.Name(), "tun_flags")); err == nil {
			links = append(links, entry.Name())
		}
	}
	return links
}

func (s *LinuxSystem) ReadFile(path string) ([]byte, bool, error) {
	content, err := readBounded(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	return content, err == nil, err
}

func (s *LinuxSystem) WriteFile(path string, content []byte) error {
	if content == nil {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return permission(err)
		}
		return nil
	}
	return permission(writeAtomic(path, content))
}

func writeAtomic(path string, content []byte) error {
	mode := os.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	temporary, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer os.Remove(temporary.Name())
	if _, err := temporary.Write(content); err != nil {
		_ = temporary.Close()
		return err
	}
	if err := temporary.Chmod(mode); err != nil {
		_ = temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	return os.Rename(temporary.Name(), path)
}

var errNoProxyStores = errors.New("no desktop proxy stores")

func (s *LinuxSystem) ReadProxy(ctx context.Context, backend string) (map[string]string, error) {
	if s.Proxies == nil {
		return nil, errNoProxyStores
	}
	return s.Proxies.ReadBackend(ctx, backend)
}

func (s *LinuxSystem) RestoreProxy(ctx context.Context, backend string, keys map[string]string) error {
	if s.Proxies == nil {
		return errNoProxyStores
	}
	return s.Proxies.WriteBackend(ctx, backend, keys)
}

func (s *LinuxSystem) PointProxy(ctx context.Context, backend string, to *ProxyTarget) error {
	if s.Proxies == nil {
		return errNoProxyStores
	}
	if to == nil {
		return s.Proxies.ClearBackend(ctx, backend)
	}
	return s.Proxies.PointBackend(ctx, backend, to.Host, to.Port)
}

func (s *LinuxSystem) DeleteRule(ctx context.Context, raw []byte) error {
	return changeRule(ctx, raw, false)
}
func (s *LinuxSystem) AddRule(ctx context.Context, raw []byte) error {
	return changeRule(ctx, raw, true)
}

// Terminate sends SIGTERM only to the process that still has startTime, so
// a reused pid is never hit.
func (s *LinuxSystem) Terminate(pid int, startTime uint64) error {
	process, ok := readProcess(s.ProcRoot, pid)
	if !ok || process.StartTime != startTime {
		return nil
	}
	return permission(syscall.Kill(pid, syscall.SIGTERM))
}

func permission(err error) error {
	if errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES) {
		return fmt.Errorf("%w: %v", ErrPrivilege, err)
	}
	return err
}

// NewSystem is the real machine; nil off Linux (system_other.go).
func NewSystem(proxies ProxyStores, daemon func(ctx context.Context) Daemon) System {
	return NewLinuxSystem(proxies, daemon)
}

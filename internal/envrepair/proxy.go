package envrepair

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/HengXin666/hx-pxy/internal/sysproxy"
)

// ProxyStores reads and writes each system proxy backend (*sysproxy.Service).
type ProxyStores interface {
	ReadAll(ctx context.Context) []ProxyBackend
	ReadBackend(ctx context.Context, name string) (map[string]string, error)
	WriteBackend(ctx context.Context, name string, keys map[string]string) error
	PointBackend(ctx context.Context, name, host string, port int) error
	ClearBackend(ctx context.Context, name string) error
}

// ProxyReader is a System that reads the proxy part of Facts alone
// (LinuxSystem.ProxyFacts), cheap enough for every checkup.
type ProxyReader interface {
	ProxyFacts(ctx context.Context) Facts
}

// Owners of a proxy port.
const (
	OwnerHXPxy   = "hx-pxy"
	OwnerVerge   = "clash-verge"
	OwnerUnknown = "unknown"
)

// HistoricalPorts are mixed, socks and http ports earlier hx-pxy versions
// took: the desktop default 7897, the 12334-12336 it moved to beside Clash
// on 12333, and the service role's block from 17897.
func HistoricalPorts() []int {
	ports := []int{7897, 12334, 12335, 12336}
	for port := 17897; port < 17897+64; port++ {
		ports = append(ports, port)
	}
	return ports
}

// portOwner: the configured ports are hx-pxy's first, then what Clash
// Verge's settings name, then the ports hx-pxy took before or wrote into
// its own environment file.
func portOwner(f Facts, port int) string {
	switch {
	case slices.Contains(f.Daemon.Ports, port):
		return OwnerHXPxy
	case slices.Contains(f.Daemon.ForeignPorts, port):
		return OwnerVerge
	case slices.Contains(f.Daemon.PastPorts, port) || slices.Contains(ownFilePorts(f), port):
		return OwnerHXPxy
	}
	return OwnerUnknown
}

// ownFilePorts are the proxy ports in environment.d files hx-pxyd wrote.
func ownFilePorts(f Facts) []int {
	var ports []int
	for _, file := range f.EnvironmentFiles {
		if !bytes.HasPrefix(file.Content, []byte(sysproxy.OwnEnvironmentMarker)) {
			continue
		}
		scanner := bufio.NewScanner(bytes.NewReader(file.Content))
		for scanner.Scan() {
			if _, port, ok := proxyLine(scanner.Text()); ok {
				ports = append(ports, port)
			}
		}
	}
	return ports
}

// proxyLine reads a VAR=URL proxy variable at a loopback address.
func proxyLine(line string) (string, int, bool) {
	key, value, found := strings.Cut(strings.TrimSpace(line), "=")
	if !found || !slices.Contains(proxyVariables, strings.ToLower(strings.TrimSpace(key))) {
		return "", 0, false
	}
	value = strings.Trim(strings.TrimSpace(value), `"'`)
	if !strings.Contains(value, "://") {
		value = "http://" + value
	}
	parsed, err := url.Parse(value)
	if err != nil || !loopback(parsed.Hostname()) {
		return "", 0, false
	}
	port, err := strconv.Atoi(parsed.Port())
	if err != nil || port <= 0 {
		return "", 0, false
	}
	return parsed.Hostname(), port, true
}

// waitingForUs is hx-pxy's own port while its desktop proxy is on: dead
// because Mihomo is down, which is not a leftover to repair.
func waitingForUs(f Facts, port int) bool {
	return f.Daemon.SystemProxyOn && port == f.Daemon.MixedPort
}

// repairTarget is where an hx-pxy value goes: the current mixed port while
// the desktop proxy is on, else nowhere (proxy off).
func repairTarget(f Facts) *ProxyTarget {
	if f.Daemon.SystemProxyOn && f.Daemon.MixedPort > 0 {
		return &ProxyTarget{Host: "127.0.0.1", Port: f.Daemon.MixedPort}
	}
	return nil
}

var backendLabels = map[string]string{
	sysproxy.BackendKDE:       "KDE 系统代理 (kioslaverc)",
	sysproxy.BackendGSettings: "GSettings 系统代理 (Firefox, Chrome, GTK 应用读它)",
}

// legacyBackend is the backend an OpDesktop backup's desktop names.
func legacyBackend(desktop string) string {
	if desktop == sysproxy.DesktopGNOME {
		return sysproxy.BackendGSettings
	}
	return desktop
}

// BackendLabel is the plain name of a proxy store.
func BackendLabel(name string) string {
	if label, ok := backendLabels[name]; ok {
		return label
	}
	return name
}

/*
体检与修复环境逐个后端查系统代理死端口
.agents/notes/implemented/feature/2026-12-30-proxy-stale-check.md
*/
func detectProxyBackends(f Facts) []Action {
	var actions []Action
	for _, backend := range f.ProxyBackends {
		port := backend.Port
		// The environment file is one of the environment.d files
		// detectEnvironmentFiles repairs.
		if backend.Name == sysproxy.BackendEnv || backend.Mode != sysproxy.ModeManual || port <= 0 || !loopback(backend.Host) || portLive(f, port) || waitingForUs(f, port) {
			continue
		}
		label := BackendLabel(backend.Name)
		id := fmt.Sprintf("system_proxy:%s:%d", backend.Name, port)
		dead := fmt.Sprintf("%s 指向 127.0.0.1:%d, 没有程序在听", label, port)
		switch portOwner(f, port) {
		case OwnerVerge:
			actions = append(actions, Action{ID: id, Kind: KindSystemProxy, Privilege: PrivilegeReport, Target: backend.Name,
				Summary: dead + "; 是 Clash Verge 设置里的端口, 只报告", Manual: backendManual(backend.Name), step: Step{Op: OpNone}})
			continue
		case OwnerUnknown:
			actions = append(actions, Action{ID: id, Kind: KindSystemProxy, Privilege: PrivilegeReport, Target: backend.Name,
				Summary: dead + "; 不是 hx-pxy 的端口, 只报告", Manual: backendManual(backend.Name), step: Step{Op: OpNone}})
			continue
		}
		target := repairTarget(f)
		summary := dead + "; 是 hx-pxy 的端口, 改为不用代理"
		if target != nil {
			summary = fmt.Sprintf("%s; 是 hx-pxy 以前的端口, 改成当前的 127.0.0.1:%d", dead, target.Port)
		}
		actions = append(actions, Action{
			ID: id, Kind: KindSystemProxy, Privilege: PrivilegeUser, Target: backend.Name, Summary: summary,
			Undoable: true, step: Step{Op: OpProxyBackend, Backend: backend.Name, ProxyTo: target},
		})
	}
	return actions
}

// backendManuals turn a desktop store's proxy off by hand, for a dead port
// hx-pxy does not own and so only reports.
var backendManuals = map[string]string{
	sysproxy.BackendGSettings: "gsettings set org.gnome.system.proxy mode 'none'",
	sysproxy.BackendKDE:       "kwriteconfig6 --file kioslaverc --group 'Proxy Settings' --key ProxyType 0",
}

func backendManual(name string) string { return backendManuals[name] }

// ProxyModeUnread is the mode of a backend whose read failed.
const ProxyModeUnread = "unread"

// ProxyState is one proxy backend as the checkup lists it: a desktop store,
// an environment.d file with proxy variables, or a git config proxy (Reader
// "git"). Manual turns a value hx-pxy does not own off by hand.
type ProxyState struct {
	Backend   string
	Label     string
	Reader    string
	Manual    string
	Mode      string
	Host      string
	Port      int
	Listening bool
	Owner     string
}

// ProxyStates lists every backend in the facts with whether its port has a
// listener and whose port it is.
func ProxyStates(f Facts) []ProxyState {
	states := []ProxyState{}
	for _, backend := range f.ProxyBackends {
		if backend.Name == sysproxy.BackendEnv {
			continue // listed with the other environment.d files below
		}
		state := ProxyState{Backend: backend.Name, Label: BackendLabel(backend.Name), Mode: backend.Mode, Host: backend.Host, Port: backend.Port}
		if backend.Error != "" {
			state.Mode = ProxyModeUnread
		}
		if backend.Port > 0 {
			state.Listening, state.Owner = portLive(f, backend.Port), portOwner(f, backend.Port)
		}
		if state.Owner != OwnerHXPxy {
			state.Manual = backendManual(backend.Name)
		}
		states = append(states, state)
	}
	for _, file := range f.EnvironmentFiles {
		scanner := bufio.NewScanner(bytes.NewReader(file.Content))
		for scanner.Scan() {
			host, port, ok := proxyLine(scanner.Text())
			if !ok {
				continue
			}
			name := "environment.d/" + filepath.Base(file.Path)
			states = append(states, ProxyState{Backend: name, Label: name, Mode: sysproxy.ModeManual, Host: host, Port: port,
				Listening: portLive(f, port), Owner: portOwner(f, port)})
			break
		}
	}
	return append(states, gitProxyStates(f)...)
}

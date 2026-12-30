// Package usage folds live connections into who used which group and node, and keeps bounded rolling totals.
package usage

import (
	"net/netip"
	"path/filepath"
	"strings"
)

// Kind is where a connection came from.
type Kind string

const (
	// KindService: through one of hx-pxy's own listeners (a proxy service, a shared inbound slot).
	KindService Kind = "service"
	// KindApp: a process on this machine, through TUN, the system proxy or the mixed port.
	KindApp Kind = "app"
	// KindDevice: another machine or a container, by source address.
	KindDevice Kind = "device"
	// KindLocal: this machine, with no process Mihomo could name.
	KindLocal Kind = "local"
	// KindAgent: an Agent or tool through a listener made for them: the unified entry's hub, or the
	// fastest-node exit (POST /fetch-proxy) hx-pxy hands to Agents and its own downloads.
	KindAgent Kind = "agent"
)

// agentInbounds are the listeners whose callers are Agents rather than people; the value is the label.
var agentInbounds = map[string]string{
	"hxe-hub":    "统一入口",
	"hx-fastest": "最快出口",
}

// ServiceInboundPrefix starts the inbound name of every listener hx-pxy compiles.
const ServiceInboundPrefix = "hx-in-"

// Identity is one consumer. Key is stable across samples; Label is what a person reads.
type Identity struct {
	Key     string `json:"key"`
	Kind    Kind   `json:"kind"`
	Label   string `json:"label"`
	App     string `json:"app,omitempty"`
	Process string `json:"process,omitempty"`
	Path    string `json:"path,omitempty"`
	Icon    string `json:"icon,omitempty"`
	Inbound string `json:"inbound,omitempty"`
	User    string `json:"user,omitempty"`
	Source  string `json:"source,omitempty"`
}

// Flow is one connection in one sample: its identity facts, its route and the bytes since the previous sample.
type Flow struct {
	ID, Process, ProcessPath             string
	Inbound, InboundType, InboundUser    string
	Source, Rule, RulePayload, Host      string
	Chains                               []string
	UpDelta, DownDelta, UpRate, DownRate int64
}

// Apps names a desktop application from its executable.
type Apps interface {
	Lookup(path, process string) (name, icon string, ok bool)
}

// Identify picks the consumer of a flow: an hx-pxy listener first (with the app behind it when Mihomo knows
// the process), then the app, then the source device, then this machine by inbound type.
/*
使用者按 Listener > 进程 > 来源地址 > 本机 识别; 显示名 > 进程名 > 路径
.agents/notes/implemented/feature/2026-12-29-client-usage-ledger.md
*/
func Identify(flow Flow, apps Apps) Identity {
	process := flow.Process
	if process == "" && flow.ProcessPath != "" {
		process = filepath.Base(flow.ProcessPath)
	}
	app := ""
	icon := ""
	if process != "" {
		app = process
		if apps != nil {
			if name, appIcon, ok := apps.Lookup(flow.ProcessPath, process); ok {
				app, icon = name, appIcon
			}
		}
	}
	id := Identity{App: app, Process: process, Path: flow.ProcessPath, Icon: icon, Source: sourceHost(flow.Source)}
	switch {
	case agentInbounds[flow.Inbound] != "":
		id.Kind, id.Inbound, id.User = KindAgent, flow.Inbound, flow.InboundUser
		id.Key, id.Label = "agent:"+flow.Inbound, agentInbounds[flow.Inbound]
		if process != "" {
			id.Key += "|" + process
			id.Label += " · " + app
		}
	case strings.HasPrefix(flow.Inbound, ServiceInboundPrefix):
		id.Kind, id.Inbound, id.User = KindService, flow.Inbound, flow.InboundUser
		id.Key = "service:" + flow.Inbound
		if flow.InboundUser != "" {
			id.Key += "/" + flow.InboundUser
		}
		if process != "" {
			id.Key += "|" + process
		}
		id.Label = flow.Inbound
	case process != "":
		id.Kind, id.Label = KindApp, app
		id.Key = "app:" + process
		if flow.ProcessPath != "" {
			id.Key = "app:" + flow.ProcessPath
		}
	case id.Source != "" && !isThisMachine(id.Source):
		id.Kind, id.Label, id.Key = KindDevice, id.Source, "device:"+id.Source
	default:
		kind := strings.ToLower(flow.InboundType)
		if kind == "" {
			kind = "unknown"
		}
		id.Kind, id.Key, id.Label, id.Source = KindLocal, "local:"+kind, "本机 · "+flow.InboundType, ""
		if flow.InboundType == "" {
			id.Label = "本机"
		}
	}
	return id
}

func sourceHost(source string) string {
	if source == "" {
		return ""
	}
	if addr, err := netip.ParseAddrPort(source); err == nil {
		return addr.Addr().Unmap().String()
	}
	if addr, err := netip.ParseAddr(source); err == nil {
		return addr.Unmap().String()
	}
	return ""
}

// fakeIPRange is Mihomo's TUN address space; a source in it is a process here whose name Mihomo missed.
var fakeIPRange = netip.MustParsePrefix("198.18.0.0/15")

func isThisMachine(host string) bool {
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return true
	}
	return addr.IsLoopback() || addr.IsUnspecified() || fakeIPRange.Contains(addr)
}

// Hops is a flow's call chain read from the consumer outward: the matched group first, the node last.
func Hops(chains []string) []string {
	hops := make([]string, 0, len(chains))
	for index := len(chains) - 1; index >= 0; index-- {
		hops = append(hops, chains[index])
	}
	if len(hops) == 0 {
		hops = append(hops, "DIRECT")
	}
	return hops
}

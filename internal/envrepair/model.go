// Package envrepair finds what a crashed or replaced proxy client left on
// the machine (a desktop proxy at a dead port, proxy variables, ip rules
// pointing at an empty table, a stale Mihomo of ours) and repairs what is
// hx-pxy's own; what belongs to another client (Clash Verge) is only
// reported: Plan is a pure read, Apply backs up every change
// before it makes it, and Undo replays a backup in reverse.
package envrepair

import "time"

// Kind is what an action repairs.
type Kind string

const (
	KindSystemProxy     Kind = "system_proxy"
	KindEnvironmentFile Kind = "environment_file"
	KindIPRule          Kind = "ip_rule"
	KindStaleMihomo     Kind = "stale_mihomo"
	KindForeignPort     Kind = "foreign_port"
	KindResolvConf      Kind = "resolv_conf"
)

// Privilege is how an action runs. Only user and net_admin actions are ever
// executed; root ones carry a Manual command, report ones nothing to run.
type Privilege string

const (
	// PrivilegeUser runs as the desktop user (files, desktop settings, a
	// process of the same user).
	PrivilegeUser Privilege = "user"
	// PrivilegeNetAdmin uses the CAP_NET_ADMIN hx-pxyd already holds for
	// the TUN, through in-process netlink.
	PrivilegeNetAdmin Privilege = "net_admin"
	// PrivilegeRoot needs root; hx-pxyd never asks for it.
	PrivilegeRoot Privilege = "root"
	// PrivilegeReport is a finding owned by someone else.
	PrivilegeReport Privilege = "report"
)

// Action is one repair as the preview lists it. ID is stable across plans
// of the same machine state, so a preview's ids can be applied later.
type Action struct {
	ID        string    `json:"id"`
	Kind      Kind      `json:"kind"`
	Privilege Privilege `json:"privilege"`
	Target    string    `json:"target"`
	Summary   string    `json:"summary"`
	// Manual is the command a person runs for a root action.
	Manual   string `json:"manual,omitempty"`
	Undoable bool   `json:"undoable"`

	step Step
}

// Executable reports whether Apply runs the action.
func (a Action) Executable() bool {
	return a.Privilege == PrivilegeUser || a.Privilege == PrivilegeNetAdmin
}

// Op is the primitive change a Step makes.
type Op string

const (
	OpWriteFile  Op = "write_file"
	OpDesktop    Op = "desktop_proxy"
	OpDeleteRule Op = "delete_rule"
	OpTerminate  Op = "terminate"
	OpNone       Op = "none"
)

// Step is an action's change. The Before fields are filled by Apply right
// before the change, and are what Undo writes back.
type Step struct {
	Op Op `json:"op"`
	// OpWriteFile: After replaces Path, nil removes it; Before/Existed is
	// what was there.
	Path    string `json:"path,omitempty"`
	After   []byte `json:"-"`
	Before  []byte `json:"before,omitempty"`
	Existed bool   `json:"existed,omitempty"`
	// OpDesktop: DesktopAfter replaces the desktop proxy keys.
	DesktopAfter  DesktopProxy  `json:"-"`
	DesktopBefore *DesktopProxy `json:"desktopBefore,omitempty"`
	// OpDeleteRule: the rule's raw rtnetlink payload, replayed by Undo.
	Rule []byte `json:"rule,omitempty"`
	// OpTerminate: the process, identified by pid and start time.
	PID       int    `json:"pid,omitempty"`
	StartTime uint64 `json:"startTime,omitempty"`
}

// DesktopProxy is the desktop's proxy keys (KDE kioslaverc or GNOME
// gsettings) as sysproxy reads and writes them.
type DesktopProxy struct {
	Desktop string            `json:"desktop"`
	Values  map[string]string `json:"values"`
}

// Rule is one policy routing rule.
type Rule struct {
	Family   uint8
	Priority uint32
	Table    uint32
	Protocol uint8
	// Raw is the RTM_NEWRULE payload, enough to delete or re-add it.
	Raw []byte
}

// Process is one /proc entry.
type Process struct {
	PID       int
	UID       int
	StartTime uint64
	Comm      string
	Args      []string
}

// Listener is a listening TCP socket: the uid that owns it and the pid
// holding it, 0 when this user cannot read that process's fd table (another
// user, or a non-dumpable Mihomo with file capabilities).
type Listener struct {
	PID int
	UID int
}

// File is a file's content as read; Path is absolute.
type File struct {
	Path    string
	Content []byte
}

// Daemon is what hx-pxyd itself runs, which decides what counts as ours.
type Daemon struct {
	// Ports are the client ports hx-pxy is configured to serve.
	Ports []int
	// TUNActive: hx-pxy's TUN is up.
	TUNActive bool
	// Mihomo are the Mihomo processes hx-pxyd manages: the running one and
	// those still draining after an update.
	Mihomo []int
	// MihomoKnown: Mihomo is complete (false for an external Mihomo).
	MihomoKnown bool
	// RuntimeDir is the -d directory of our Mihomo.
	RuntimeDir string
	// SelfUID is the daemon's user.
	SelfUID int
}

// Facts is one read of the machine. Detectors only look at Facts.
type Facts struct {
	Daemon Daemon
	// Desktop is nil on a desktop without proxy keys (env only).
	Desktop *DesktopProxy
	// EnvironmentFiles are ~/.config/environment.d/*.conf.
	EnvironmentFiles []File
	Rules            []Rule
	// TableRoutes counts routes per routing table.
	TableRoutes map[uint32]int
	// TUNLinks are the names of the TUN devices.
	TUNLinks []string
	// Listening maps a listening TCP port to its socket.
	Listening map[int]Listener
	Processes []Process
	// ResolvConf is /etc/resolv.conf.
	ResolvConf []byte
}

// Plan is a preview.
type Plan struct {
	Actions   []Action  `json:"actions"`
	CheckedAt time.Time `json:"checkedAt"`
}

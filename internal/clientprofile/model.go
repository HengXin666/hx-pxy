// Package clientprofile is the desktop (HX_PXY_PROFILE=client) domain: Clash
// profiles, their Clash Verge Rev style enhancement layers, and the client
// switches (mode, TUN, system proxy, ports) that the compiler applies last.
//
// and docs/CLIENT_API.md.
package clientprofile

import (
	"errors"
	"time"

	"github.com/HengXin666/hx-pxy/internal/switchclose"
)

// Error codes are the stable `code` values of docs/CLIENT_API.md.
var (
	ErrNotFound          = errors.New("not_found")
	ErrInvalid           = errors.New("invalid_request")
	ErrProfileActive     = errors.New("profile_active")
	ErrRevisionConflict  = errors.New("revision_conflict")
	ErrTUNUnavailable    = errors.New("tun_unavailable")
	ErrDataplaneNotReady = errors.New("dataplane_not_running")
)

// CompileError is a profile that cannot become a data plane document. Code is
// compile_failed or name_conflict.
type CompileError struct {
	Code string
	Err  error
}

/*
客户端形态后端: Clash profile 合并进 hx-pxy 自己的数据面文档
.agents/notes/implemented/architecture/2026-12-19-client-profile-backend.md
*/
func (e *CompileError) Error() string { return e.Code + ": " + e.Err.Error() }
func (e *CompileError) Unwrap() error { return e.Err }

func compileFailed(err error) error {
	var existing *CompileError
	if errors.As(err, &existing) {
		return err
	}
	return &CompileError{Code: "compile_failed", Err: err}
}

// NameConflict reports a profile proxy or group that reuses a name the
// control plane already owns.
func NameConflict(err error) error { return &CompileError{Code: "name_conflict", Err: err} }

type ProfileType string

const (
	ProfileRemote ProfileType = "remote"
	ProfileLocal  ProfileType = "local"
)

// Profile is one complete Clash/Mihomo configuration plus where it came from.
// URL is kept only for refresh; it is never logged and leaves the API masked.
type Profile struct {
	ID                string
	Name              string
	Type              ProfileType
	URL               string
	Content           []byte
	AutoUpdateMinutes int
	UpdatedAt         time.Time
	Usage             *Usage
	LastError         string
	VergeUID          string
	Position          int
}

// Usage is the subscription-userinfo header of the last download.
type Usage struct {
	Upload   int64      `json:"upload"`
	Download int64      `json:"download"`
	Total    int64      `json:"total"`
	Expire   *time.Time `json:"expire,omitempty"`
}

type Kind string

const (
	KindMerge   Kind = "merge"
	KindRules   Kind = "rules"
	KindProxies Kind = "proxies"
	KindGroups  Kind = "groups"
	KindScript  Kind = "script"
)

// LayerOrder is the order the layers of one scope run in (CLIENT_API §3.2).
var LayerOrder = []Kind{KindMerge, KindRules, KindProxies, KindGroups, KindScript}

// GlobalLayerOrder is the order of the global layers, which run after every
// profile layer.
var GlobalLayerOrder = []Kind{KindMerge, KindScript}

// ScopeGlobal is the enhancement scope shared by every profile.
const ScopeGlobal = "global"

func ValidKind(kind Kind) bool {
	switch kind {
	case KindMerge, KindRules, KindProxies, KindGroups, KindScript:
		return true
	}
	return false
}

type Mode string

const (
	ModeRule   Mode = "rule"
	ModeGlobal Mode = "global"
	ModeDirect Mode = "direct"
)

func ValidMode(mode Mode) bool {
	return mode == ModeRule || mode == ModeGlobal || mode == ModeDirect
}

// Ports are the client inbound ports; zero leaves one off.
type Ports struct {
	Mixed int `json:"mixed"`
	Socks int `json:"socks"`
	HTTP  int `json:"http"`
	// Probe is the loopback listener the latency and speed tests dial through
	// (probe.go); zero until the first test allocates it.
	Probe int `json:"probe,omitempty"`
	// Fetch is the loopback listener that takes the fastest node (fetch_proxy.go);
	// zero until the client first asks for it.
	Fetch int `json:"fetch,omitempty"`
	// Diagnose is the loopback listener the diagnosis request goes through
	// (diagnose.go); unlike the probe it follows the rules. Zero until the
	// first diagnosis allocates it.
	Diagnose int `json:"diagnose,omitempty"`
	// Audit are the loopback listeners of the automatic IP audit, one per
	// slot (ip_audit_slots.go); all zero while it is off.
	Audit AuditPorts `json:"audit"`
}

// AuditPorts are the slot listener ports; an array keeps Ports comparable
type AuditPorts [IPAuditSlots]int

// On reports whether the slots are allocated
func (p AuditPorts) On() bool { return p[0] != 0 }

// DefaultMixedPort is the client mixed port before anything was imported.
const DefaultMixedPort = 7897

// Settings are the client switches persisted beside the profiles.
type Settings struct {
	ActiveProfile string `json:"activeProfile"`
	Mode          Mode   `json:"mode"`
	TUN           bool   `json:"tun"`
	SystemProxy   bool   `json:"systemProxy"`
	AllowLAN      bool   `json:"allowLan"`
	Ports         Ports  `json:"ports"`
	// TUNBypass is traffic that leaves by the physical NIC even with the
	// TUN on (tun_bypass.go); it only takes effect while TUN is on.
	TUNBypass TUNBypass `json:"tunBypass"`
	// CloseOnSwitch is the boolean switch close setting of documents
	// written before SwitchClose (true, the default, reads smart; false
	// off). A settings document written before the field existed decodes
	// over DefaultSettings, so it reads true. Kept in step with SwitchClose
	// so an older hx-pxyd reading the document still closes or not.
	CloseOnSwitch bool `json:"closeOnSwitch"`
	// SwitchClose is the switch close mode (switch_close.go); empty reads
	// CloseOnSwitch (SwitchCloseMode).
	SwitchClose switchclose.Mode `json:"switchClose,omitempty"`
	// StrictMode closes the TUN's silent DIRECT paths (strict_mode.go).
	StrictMode StrictMode `json:"strictMode"`
	// BlockPCDN rejects the built-in PCDN / P2P list before every profile
	// rule (pcdn.go); like CloseOnSwitch an older document reads true.
	BlockPCDN bool `json:"blockPCDN"`
	// RouteGoogleAI sends the built-in Google AI list to the Gemini class's
	// exits before every profile rule (google_ai.go); an older document
	// reads true.
	RouteGoogleAI bool `json:"routeGoogleAI"`
	// Role is service or desktop (role.go); empty until Startup resolves it,
	// which reads as desktop. RoleReason is why (RoleReason*).
	Role       Role   `json:"role,omitempty"`
	RoleReason string `json:"roleReason,omitempty"`
	// IPAudit is the automatic IP audit (ip_audit_auto.go)
	IPAudit IPAuditSettings `json:"ipAudit"`
	// SpeedSample is the automatic speed sampler (speed_sampler.go); an
	// older document reads on with the default budget
	SpeedSample SpeedSampleSettings `json:"speedSample"`
	// ModeChosen: the user picked the mode (SetMode). ModeNotice is what
	// Startup changed without asking (mode_migrate.go), shown until the
	// user picks a mode.
	ModeChosen bool   `json:"modeChosen,omitempty"`
	ModeNotice string `json:"modeNotice,omitempty"`
}

// IPAuditSettings: Auto audits every node in the background; EveryHours is
// how often a node is traced again and an exit audited again
type IPAuditSettings struct {
	Auto       bool `json:"auto"`
	EveryHours int  `json:"everyHours"`
}

// DefaultIPAuditHours is the cadence before the owner picks one
const DefaultIPAuditHours = 24

// SwitchCloseMode is the effective switch close mode of the document.
func (s Settings) SwitchCloseMode() switchclose.Mode {
	return switchclose.Resolve(s.SwitchClose, s.CloseOnSwitch)
}

func DefaultSettings() Settings {
	return Settings{Mode: ModeRule, Ports: Ports{Mixed: DefaultMixedPort}, CloseOnSwitch: true, BlockPCDN: true, RouteGoogleAI: true,
		IPAudit:     IPAuditSettings{Auto: true, EveryHours: DefaultIPAuditHours},
		SpeedSample: SpeedSampleSettings{Auto: true, DailyMB: DefaultSpeedSampleDailyMB}}
}

// Document is the active profile after every enhancement layer, plus the
// client overrides the data plane compiler applies when it merges the
// document with the control plane's own (CLIENT_API §5).
type Document struct {
	Config      map[string]any
	RuleSources []string
	Mode        Mode
	TUN         bool
	AllowLAN    bool
	Ports       Ports
	TUNBypass   TUNBypass
	Strict      StrictMode
	// BlockPCDN: the compiler rejects the built-in PCDN list first, in
	// either role (Settings.BlockPCDN).
	BlockPCDN bool
	// RouteGoogleAI: the compiler routes the built-in Google AI list to the
	// Gemini class's exits first, in either role (Settings.RouteGoogleAI).
	RouteGoogleAI bool
	// Service: the service role (role.go). TUN is then false, and the data
	// plane compiler leaves the desktop's outbound, DNS and routes alone.
	Service bool
}

// Rule sources (CLIENT_API §3.4).
const (
	SourceProfile = "profile"
	SourceClient  = "client"
)

func profileLayerSource(kind Kind) string { return "enhancement:" + string(kind) }
func globalLayerSource(kind Kind) string  { return "global:" + string(kind) }

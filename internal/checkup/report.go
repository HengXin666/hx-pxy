package checkup

import "time"

// Check statuses, worst last.
const (
	StatusPass = "pass"
	StatusSkip = "skip"
	StatusWarn = "warn"
	StatusFail = "fail"
)

// Check ids, in chain order (docs/CLIENT_API.md §3.10).
const (
	CheckDaemon        = "daemon"
	CheckMihomo        = "mihomo"
	CheckConfig        = "config"
	CheckSubscriptions = "subscriptions"
	CheckConflicts     = "conflicts"
	CheckSystemProxy   = "system_proxy"
	CheckTUN           = "tun"
	CheckDNS           = "dns"
	CheckDirect        = "direct"
	CheckProxy         = "proxy"
	CheckRemote        = "remote"
)

// Repair action ids a failing check may name. A check is Repairable only
// when the registry offers its action (repair.go). Nothing that belongs to
// Clash Verge has an action: hx-pxy only reports it (#163).
const (
	ActionApplyConfig    = "apply_config"
	ActionRefreshSources = "refresh_sources"
	// ActionOpenEnvFix is run by the client, not the daemon: it opens the
	// environment repair preview (§3.9), where the person picks what to
	// change, instead of the checkup changing the system itself.
	ActionOpenEnvFix = "open_envfix"
)

// Check is one link of the chain. Cause and Fix are plain words for the
// owner; Detail is the measured fact.
type Check struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	Status     string `json:"status"`
	Detail     string `json:"detail"`
	Cause      string `json:"cause,omitempty"`
	Fix        string `json:"fix,omitempty"`
	Action     string `json:"action,omitempty"`
	Repairable bool   `json:"repairable"`
}

// Report is the answer of POST /checkup. Verdict is the worst status of the
// chain (ok | warn | fail); Summary is the first failing check's cause, or
// the first warning's, in chain order.
type Report struct {
	Verdict    string    `json:"verdict"`
	Summary    string    `json:"summary"`
	First      string    `json:"first,omitempty"`
	Checks     []Check   `json:"checks"`
	At         time.Time `json:"at"`
	DurationMs int       `json:"durationMs"`
}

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
	CheckMode          = "mode"
	CheckSubscriptions = "subscriptions"
	CheckConflicts     = "conflicts"
	CheckSystemProxy   = "system_proxy"
	CheckTUN           = "tun"
	CheckDNS           = "dns"
	CheckClock         = "clock"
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
	// ActionRuleMode switches the proxy mode back to rule.
	ActionRuleMode = "rule_mode"
	// ActionBestNode selects the fastest live member of the group the
	// rules pick for the probe URL.
	ActionBestNode = "best_node"
	// ActionRepinListeners moves listeners pinned to a retired node onto a
	// live node of the same region (listener.Service.Repin).
	ActionRepinListeners = "repin_listeners"
)

// Check is one link of the chain. Cause and Fix are plain words for the
// owner; Detail is the measured fact. Manual is a command the owner copies
// and runs for what hx-pxy does not change itself (their own files, root,
// another program).
type Check struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	Status     string `json:"status"`
	Detail     string `json:"detail"`
	Cause      string `json:"cause,omitempty"`
	Fix        string `json:"fix,omitempty"`
	Action     string `json:"action,omitempty"`
	Repairable bool   `json:"repairable"`
	Manual     string `json:"manual,omitempty"`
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

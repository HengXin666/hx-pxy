package checkup

import "time"

// Facts is everything one checkup read, layer by layer. Each layer is a
// Probe: Ran false means the source is not wired here, Err is why reading it
// failed (ErrTimeout when its time limit ran out). Evaluate turns Facts into
// the ordered chain of checks; it reads nothing else.
type Facts struct {
	Daemon    DaemonFacts
	Dataplane DataplaneFacts
	Client    Probe[ClientFacts]
	// ProxyBackends is every system proxy backend: the desktop stores and
	// the environment.d files with proxy variables.
	ProxyBackends Probe[[]ProxyBackendFact]
	Subscriptions Probe[[]SourceFact]
	// Pins are the enabled listeners pinned to a node that can no longer
	// carry traffic, with the node repin_listeners would move each onto.
	Pins      Probe[[]PinFact]
	Processes Probe[[]Process]
	// RouteDevice is the interface the kernel picks for a public address
	// (`ip route get 1.1.1.1`): the managed TUN when it holds the route.
	RouteDevice Probe[string]
	DNS         Probe[DNSFact]
	Direct      Probe[int] // DIRECT's URL test in ms; 0 is no answer
	Exit        Probe[ExitFact]
	// InfoNodes are the subscription's pseudo nodes that carry the plan
	// in their name (剩余流量：0 GB, 套餐到期：2026-12-01).
	InfoNodes Probe[[]string]
	// Nameservers are /etc/resolv.conf's nameserver addresses.
	Nameservers Probe[[]string]
	// ClockSkew is the local clock minus a web server's Date header.
	ClockSkew Probe[time.Duration]
	// RemoteUnits are the remote tunnel user units set to start at login
	// (hxoad.service under default.target.wants).
	RemoteUnits Probe[[]string]
	// Now is when the checkup ran, for expiry dates.
	Now time.Time
}

// Probe is one layer's reading.
type Probe[T any] struct {
	Value T
	Ran   bool
	Err   string
}

// ErrTimeout is Probe.Err when a layer's time limit ran out.
const ErrTimeout = "timeout"

// DaemonFacts are the answering daemon itself.
type DaemonFacts struct {
	Version string
	Profile string
}

// DataplaneFacts are the managed Mihomo as the manager last saw it.
type DataplaneFacts struct {
	Available        bool
	Running          bool
	State            string
	PID              int
	Version          string
	LastError        string
	Degraded         string
	ClientLayerError string
	DrainingPIDs     []int
	Conflicts        []PortConflict
	// Withheld counts the enabled listeners the running document leaves
	// out, by reason (pinned_node_unavailable, bridge_absent, ...).
	Withheld map[string]int
}

// PinFact is one enabled listener whose pinned node a subscription retired
// (or that was disabled or deleted). Replacement is the live node of the same
// region repin_listeners would pin instead; empty when there is none.
type PinFact struct {
	Listener    string
	Node        string
	Replacement string
}

// PortConflict is a port another process held at the last apply.
type PortConflict struct {
	Endpoint string
	Port     int
	Comm     string
	MovedTo  int
}

// ClientFacts are the client layer's /status and its profiles.
type ClientFacts struct {
	Mode           string
	ActiveProfile  string
	LastApplyError string
	Coexist        string
	SystemProxy    SystemProxyFact
	TUN            TUNFact
	ForeignTUN     []string
	Verge          VergeFact
	MixedPort      int
	Profiles       []SourceFact
}

type SystemProxyFact struct {
	Enabled bool
	Applied bool
	Desktop string
}

// ProxyBackendFact is one system proxy backend. Mode is manual, none,
// auto, other or unread (its read failed); Listening: a TCP listener holds Port; Owner is whose port it is
// (ProxyOwner*, empty when unknown).
// Reader is who reads it besides the desktop: "" for a system proxy store,
// "git" for a git config proxy, which only git reads. Manual is the command
// that turns it off by hand, for a value hx-pxy does not change itself.
type ProxyBackendFact struct {
	Name      string
	Reader    string
	Manual    string
	Label     string
	Mode      string
	Host      string
	Port      int
	Listening bool
	Owner     string
}

type TUNFact struct {
	Enabled      bool
	Available    bool
	Reason       string
	Active       bool
	ActiveReason string
}

// VergeFact is what is left of Clash Verge on the host.
type VergeFact struct {
	ServiceActive  bool
	ServiceEnabled bool
	Processes      []string
	TUN            []string
}

// SourceFact is one subscription or client profile; FailureCode empty is a
// source whose last refresh worked.
type SourceFact struct {
	Kind                string // server | profile
	Name                string
	Enabled             bool
	Active              bool
	FailureCode         string
	FailureMessage      string
	ConsecutiveFailures int
	// Usage is the plan the last download's subscription-userinfo
	// header reported, nil without one.
	Usage *SourceUsage
}

// SourceUsage is a subscription's traffic in bytes and its expiry.
type SourceUsage struct {
	Used   int64
	Total  int64
	Expire *time.Time
}

// Process is one running process of interest (/proc/<pid>/comm).
type Process struct {
	PID  int
	Comm string
}

// DNSFact is the system resolver's answer for the probe host.
type DNSFact struct {
	Host   string
	Addrs  []string
	FakeIP bool
	Ms     int
}

// ExitFact is the exit the rules pick for the probe URL and its URL test.
// When the exit does not answer, Sampled other members of Group were
// tested as well: Alive of them answered, Best the fastest at BestMs.
type ExitFact struct {
	Host    string
	Rule    string
	Chain   []string
	Exit    string
	Ms      int // 0 is no answer
	Group   string
	Sampled int
	Alive   int
	Best    string
	BestMs  int
}

package checkup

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
	Processes     Probe[[]Process]
	// RouteDevice is the interface the kernel picks for a public address
	// (`ip route get 1.1.1.1`): the managed TUN when it holds the route.
	RouteDevice Probe[string]
	DNS         Probe[DNSFact]
	Direct      Probe[int] // DIRECT's URL test in ms; 0 is no answer
	Exit        Probe[ExitFact]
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
type ProxyBackendFact struct {
	Name      string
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
type ExitFact struct {
	Host  string
	Rule  string
	Chain []string
	Exit  string
	Ms    int // 0 is no answer
}

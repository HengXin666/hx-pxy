package clientprofile

import (
	"context"
	"errors"
	"time"

	"github.com/HengXin666/hx-pxy/internal/clientprofile/groupsdelta"
)

// ErrDataplaneUnavailable is a data plane that cannot run at all (no Mihomo
// binary). A change still persists; the status reports the apply error.
var ErrDataplaneUnavailable = errors.New("dataplane_unavailable")

// Dataplane is what the client service needs from internal/dataplane. The
// Mihomo manager implements it; handlers never reach the controller directly.
type Dataplane interface {
	// ApplyClient recompiles and applies the whole document, including the
	// client document this service supplies through ClientDocument.
	ApplyClient(ctx context.Context) error
	// ValidateClient compiles the merged document for a candidate client
	// document and validates it without applying it.
	ValidateClient(ctx context.Context, document Document) error
	ClientStatus() DataplaneStatus
	TUNAvailability(ctx context.Context) TUNAvailability
	ClientGroups(ctx context.Context) ([]Group, error)
	// ClientGroupNow answers the selected member of one group ClientGroups
	// lists, ErrNotFound for any other name.
	ClientGroupNow(ctx context.Context, group string) (string, error)
	SelectProxy(ctx context.Context, group, proxy string) error
	GroupDelay(ctx context.Context, group, url string, timeout time.Duration) (map[string]int, error)
	ProxyDelay(ctx context.Context, proxy, url string, timeout time.Duration) (int, error)
	Connections(ctx context.Context) (ConnectionsSnapshot, error)
	CloseConnection(ctx context.Context, id string) error
	CloseConnections(ctx context.Context) error
	// CloseConnectionsVia closes every live connection whose chain reaches
	// group through previous (the member just left) and reports how many it
	// closed; an empty previous closes every connection through group.
	CloseConnectionsVia(ctx context.Context, group, previous string) (int, error)
	// DNSQuery resolves host with the data plane's own resolver (A and
	// AAAA); ControllerPing is one round trip to its controller and answers
	// its version. Both serve the diagnosis (diagnose.go).
	DNSQuery(ctx context.Context, host string) ([]string, error)
	ControllerPing(ctx context.Context) (string, error)
	// OpenConnectionLog follows the data plane's per-connection log lines
	// (rule match and dial errors) for the diagnosis (diagnose_log.go).
	OpenConnectionLog(ctx context.Context) (ConnectionLogReader, error)
	ClientRules(ctx context.Context) ([]Rule, error)
	// RuleProviders lists the running rule providers (RULE-SET sources);
	// RefreshRuleProvider downloads one again.
	RuleProviders(ctx context.Context) ([]RuleProvider, error)
	RefreshRuleProvider(ctx context.Context, name string) error
}

type DataplaneStatus struct {
	Running        bool   `json:"running"`
	Version        string `json:"version"`
	LastApplyError string `json:"lastApplyError"`
	// Coexist is "foreign_tun" while another program's TUN owns the default
	// route and the running document makes way for it (outbound follows the
	// system routes, DNS without fake-ip); empty otherwise.
	Coexist string `json:"coexist"`
	// TUN is the client TUN as the data plane runs it (R13); the status
	// turns it into tun.active / tun.activeReason. Not part of the JSON.
	TUN DataplaneTUN `json:"-"`
	// Ports are the client ports the running document serves: a port
	// another process held moved to the next free one or was left out.
	// Known is false while nothing runs; /status then reports the stored
	// ports. Not part of the JSON.
	Ports DataplanePorts `json:"-"`
}

// DataplanePorts are the client ports as the data plane actually bound them;
// 0 is a port the running document does not serve.
type DataplanePorts struct {
	Known bool
	Mixed int
	Socks int
	HTTP  int
}

// DataplaneTUN is what the running data plane does with the client TUN.
type DataplaneTUN struct {
	// InDocument: the accepted document turns the managed TUN on.
	InDocument bool
	// Withheld: the profile turns the TUN on but the document leaves it
	// off (a foreign TUN was up when it compiled).
	Withheld bool
	// DeviceUp: the managed TUN device exists and is up.
	DeviceUp bool
}

// TUN unavailability reasons (CLIENT_API §3.1).
const (
	TUNReasonNoCapability = "no_capability"
	TUNReasonForeignTUN   = "foreign_tun"
	// TUNReasonServiceRole: the service role never opens a TUN (role.go).
	TUNReasonServiceRole = "service_role"
)

// tun.activeReason codes (CLIENT_API §3.1): why a switched-on TUN is not
// active. Each is a whole code, never a prefix to parse: for "withheld" the
// cause, when known, is tun.reason (foreign_tun / no_capability).
const (
	TUNActiveDataplaneNotRunning = "dataplane_not_running"
	TUNActiveWithheld            = "withheld"
	TUNActiveDeviceDown          = "device_down"
)

type TUNAvailability struct {
	Available bool
	Reason    string
	Foreign   []string
	// BypassReason is why the TUN bypass routes cannot be kept
	// (TUNReasonNoCapability: the daemon lacks CAP_NET_ADMIN).
	BypassReason string
}

// Group and GroupMember live with the groups.delta diff, which the client mock
// shares without the rest of this package.
type (
	Group       = groupsdelta.Group
	GroupMember = groupsdelta.GroupMember
)

type Connection struct {
	ID          string `json:"id"`
	Host        string `json:"host"`
	Destination string `json:"destination"`
	Network     string `json:"network"`
	Process     string `json:"process"`
	// ProcessPath: the executable Mihomo matched the connection to; the 用量 page names the app from it.
	ProcessPath string   `json:"processPath,omitempty"`
	Rule        string   `json:"rule"`
	RulePayload string   `json:"rulePayload"`
	Chains      []string `json:"chains"`
	// Inbound / InboundType / InboundPort: the Mihomo listener the connection
	// entered by (inboundName, metadata type such as Tun or HTTP, inboundPort);
	// the client's 拓扑 page groups its 入口 column by them (CLIENT_API §3.4).
	Inbound string `json:"inbound,omitempty"`
	// InboundUser: the username the connection authenticated with on that listener (a shared inbound slot).
	InboundUser string `json:"inboundUser,omitempty"`
	// Source: where the connection came from, host:port as Mihomo saw it (a LAN device, a container, or this
	// machine); empty when Mihomo reports none.
	Source      string    `json:"source,omitempty"`
	InboundType string    `json:"inboundType,omitempty"`
	InboundPort int       `json:"inboundPort,omitempty"`
	Upload      int64     `json:"upload"`
	Download    int64     `json:"download"`
	UpSpeed     int64     `json:"upSpeed"`
	DownSpeed   int64     `json:"downSpeed"`
	Start       time.Time `json:"start"`
}

type ConnectionsSnapshot struct {
	UploadTotal   int64        `json:"uploadTotal"`
	DownloadTotal int64        `json:"downloadTotal"`
	Items         []Connection `json:"items"`
}

type Rule struct {
	Type    string `json:"type"`
	Payload string `json:"payload"`
	Proxy   string `json:"proxy"`
	Source  string `json:"source"`
}

// RuleProvider is one rule-providers entry as the running data plane reports
// it (CLIENT_API §3.4).
type RuleProvider struct {
	Name        string `json:"name"`
	Behavior    string `json:"behavior"`
	Format      string `json:"format"`
	VehicleType string `json:"vehicleType"`
	RuleCount   int    `json:"ruleCount"`
	// UpdatedAt is RFC 3339 when the data plane's answer parses, else its
	// own text; empty when it never reported one.
	UpdatedAt string `json:"updatedAt"`
}

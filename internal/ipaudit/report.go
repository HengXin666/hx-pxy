// Package ipaudit writes the 验货单 of a node's exit IP: what kind of
// network it is (type) and how well it is treated (quality) are two separate
// verdicts, each built from Findings that name their source, the value read
// and when, so the owner can re-check every line. Every request goes through
// the node (a Fetcher the caller builds), never from the daemon's own
// address. What could not be learned stays unknown; nothing is guessed
package ipaudit

import "time"

// Axis is what a finding speaks to. Only reputation and live findings move
// the quality grade; type and asn findings only feed the type verdict
type Axis string

const (
	AxisType       Axis = "type"
	AxisASN        Axis = "asn"
	AxisReputation Axis = "reputation"
	AxisLive       Axis = "live"
	AxisAI         Axis = "ai"
	AxisStream     Axis = "stream"
)

// Signal is a finding's direction for quality; info findings are context
type Signal string

const (
	SignalGood Signal = "good"
	SignalBad  Signal = "bad"
	SignalInfo Signal = "info"
)

// Check names what a finding measured; the type verdict reads these
type Check string

const (
	CheckASNUsage        Check = "asn.usage"        // value: a NetClass
	CheckIPUsage         Check = "ip.usage"         // value: a NetClass
	CheckGeoCountry      Check = "geo.country"      // ISO alpha-2
	CheckRegistryCountry Check = "registry.country" // ISO alpha-2 from RDAP
	CheckBroadcast       Check = "ip.broadcast"     // "true" / "false"
	CheckAnycast         Check = "ip.anycast"
	CheckASN             Check = "asn"
	CheckPrivacy         Check = "privacy" // value: vpn, proxy, tor, relay or none
	CheckRisk            Check = "risk"    // a provider's own score, as text
	CheckBlocklist       Check = "blocklist"
	CheckReports         Check = "abuse.reports"
	CheckScanning        Check = "scanning"
	CheckOpenPorts       Check = "ports"
	CheckNeighbours      Check = "neighbours.24"
	CheckHumanShare      Check = "asn.human"
	CheckUsers           Check = "asn.users"
	CheckGuest           Check = "guest" // a live guest page
	CheckRegion          Check = "ai.region"
)

// NetClass is one source's network classification, normalized
type NetClass string

const (
	NetHosting     NetClass = "hosting"
	NetISP         NetClass = "isp"
	NetResidential NetClass = "residential"
	NetMobile      NetClass = "mobile"
	NetBusiness    NetClass = "business"
	NetEducation   NetClass = "education"
)

// Kind groups reputation sources into independent evidence families; an A
// grade needs clean answers from two of them
type Kind string

const (
	KindBlocklist  Kind = "blocklist"
	KindReports    Kind = "reports"
	KindThreat     Kind = "threat"
	KindProxyIntel Kind = "proxy-intel"
)

// Finding is one fact read through the node
type Finding struct {
	Axis   Axis   `json:"axis"`
	Source string `json:"source"`
	Check  Check  `json:"check"`
	Value  string `json:"value"`
	Signal Signal `json:"signal"`
	// Kind is the evidence family of a reputation finding
	Kind Kind `json:"kind,omitempty"`
	// Penalty is the quality points a bad finding costs
	Penalty int    `json:"penalty,omitempty"`
	Note    string `json:"note"`
	// URL is a page a person can open to re-check; never carries a key
	URL string    `json:"url,omitempty"`
	At  time.Time `json:"at"`
}

// SkipReason says why a source gave no findings
type SkipReason string

const (
	SkipNoKey       SkipReason = "no_key"
	SkipRateLimited SkipReason = "rate_limited"
	SkipFailed      SkipReason = "failed"
)

// SourceError is a source that answered nothing usable; it is not evidence
type SourceError struct {
	Source string     `json:"source"`
	Reason SkipReason `json:"reason"`
	Detail string     `json:"detail,omitempty"`
	At     time.Time  `json:"at"`
}

// IPType is the type verdict
type IPType string

const (
	TypeUnknown     IPType = "unknown"
	TypeDatacenter  IPType = "datacenter"         // 机房
	TypePseudo      IPType = "pseudo-residential" // 伪家宽: ISP ASN, hosted deployment
	TypeResidential IPType = "residential"        // 住宅 / 家宽
	TypeMobile      IPType = "mobile"
)

// Origin is whether the range is registered where it is located
type Origin string

const (
	OriginUnknown   Origin = "unknown"
	OriginNative    Origin = "native"    // 原生
	OriginBroadcast Origin = "broadcast" // 广播
)

// Confidence is how firmly the evidence supports a verdict
type Confidence string

const (
	ConfidenceLow    Confidence = "low"
	ConfidenceMedium Confidence = "medium"
	ConfidenceHigh   Confidence = "high"
)

// Reason is one line behind a verdict; Findings index Report.Findings
type Reason struct {
	Text     string `json:"text"`
	Findings []int  `json:"findings,omitempty"`
}

// TypeVerdict says what kind of network the exit is
type TypeVerdict struct {
	Type       IPType     `json:"type"`
	Origin     Origin     `json:"origin"`
	Confidence Confidence `json:"confidence,omitempty"`
	Reasons    []Reason   `json:"reasons"`
}

// Grade is the quality verdict; GradeUnknown when evidence is too thin
type Grade string

const (
	GradeUnknown Grade = "unknown"
	GradeA       Grade = "A"
	GradeB       Grade = "B"
	GradeC       Grade = "C"
	GradeD       Grade = "D"
	GradeF       Grade = "F"
)

// QualityVerdict says how the exit is treated, from reputation and live
// guest tests only; the network type never adds or removes points
type QualityVerdict struct {
	Grade Grade `json:"grade"`
	// Score is 0..100, -1 with GradeUnknown
	Score   int      `json:"score"`
	Reasons []Reason `json:"reasons"`
}

// Service is an AI service whose availability is checked through the node
type Service string

const (
	ServiceClaude Service = "claude"
	ServiceOpenAI Service = "openai"
	ServiceGemini Service = "gemini"
)

// AIServices are checked on every audit
var AIServices = []Service{ServiceClaude, ServiceOpenAI, ServiceGemini}

// Access is one AI service's answer
type Access string

const (
	AccessUnknown Access = "unknown"
	AccessYes     Access = "yes"
	AccessNo      Access = "no"
)

// AIAccess is one AI service's verdict with the region it saw
type AIAccess struct {
	Access Access `json:"access"`
	Region string `json:"region,omitempty"`
}

// Report is the 验货单 of one exit
type Report struct {
	IP string `json:"ip"`
	// OtherExits are different addresses sources saw: a rotating exit
	OtherExits []string             `json:"otherExits,omitempty"`
	ASN        int                  `json:"asn,omitempty"`
	Org        string               `json:"org,omitempty"`
	Country    string               `json:"country,omitempty"`
	Type       TypeVerdict          `json:"type"`
	Quality    QualityVerdict       `json:"quality"`
	AI         map[Service]AIAccess `json:"ai"`
	Streaming  map[Stream]AIAccess  `json:"streaming"`
	Tags       []Tag                `json:"tags"`
	Findings   []Finding            `json:"findings"`
	Skipped    []SourceError        `json:"skipped,omitempty"`
	CheckedAt  time.Time            `json:"checkedAt"`
	Cached     bool                 `json:"cached,omitempty"`
}

// OK reports whether the audit learned the exit IP at all
func (r Report) OK() bool { return r.IP != "" }

// HasTag reports whether the report carries tag
func (r Report) HasTag(tag Tag) bool {
	for _, own := range r.Tags {
		if own == tag {
			return true
		}
	}
	return false
}

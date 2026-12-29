// Package ipquality classifies a node's exit IP: who owns it, where it is,
// what kind of network it is, how risky it looks and which services answer
// through it. Every request goes through the node (a Fetcher the caller
// builds), never from the daemon's own address.
package ipquality

import (
	"time"
)

// Type is the network kind behind an exit IP.
type Type string

const (
	TypeUnknown     Type = ""
	TypeResidential Type = "residential"
	TypeISP         Type = "isp"
	TypeMobile      Type = "mobile"
	TypeHosting     Type = "hosting"
	TypeDatacenter  Type = "datacenter"
)

// RiskUnknown is Report.Risk when no provider says anything about abuse.
const RiskUnknown = -1

// Service is a site whose availability is checked through the node.
type Service string

const (
	ServiceClaude  Service = "claude"
	ServiceOpenAI  Service = "openai"
	ServiceGemini  Service = "gemini"
	ServiceYouTube Service = "youtube"
	ServiceNetflix Service = "netflix"
)

// AIServices are the checks every probe runs; media checks are opt-in.
var AIServices = []Service{ServiceClaude, ServiceOpenAI, ServiceGemini}

// UnlockStatus is the answer of one availability check.
type UnlockStatus string

const (
	UnlockUnknown UnlockStatus = "unknown"
	UnlockYes     UnlockStatus = "yes"
	UnlockNo      UnlockStatus = "no"
	// UnlockPartial is a service that works with limits (Netflix originals only)
	UnlockPartial UnlockStatus = "partial"
)

// Unlock is one availability check result.
type Unlock struct {
	Status UnlockStatus `json:"status"`
	Region string       `json:"region,omitempty"`
	Error  string       `json:"error,omitempty"`
}

// Facts is what one provider learned; zero fields are unknown.
type Facts struct {
	IP      string
	ASN     int
	Org     string
	Country string
	City    string
	// Typed is a provider that classifies networks; without one the type
	// stays unknown rather than defaulting to residential
	Typed      bool
	Mobile     bool
	Datacenter bool
	Hosting    bool
	// Business is a provider saying the range belongs to a business line,
	// the usual home of static "ISP" proxies
	Business bool
	Proxy    bool
	VPN      bool
	Tor      bool
	Abuser   bool
	// Risk is 0..100 from the provider's own score, RiskUnknown when absent
	Risk int
}

// Report is the classified exit of one node.
type Report struct {
	IP      string `json:"ip"`
	IPv6    string `json:"ipv6,omitempty"`
	HasIPv6 bool   `json:"hasIpv6"`
	ASN     int    `json:"asn,omitempty"`
	Org     string `json:"org,omitempty"`
	Country string `json:"country,omitempty"`
	City    string `json:"city,omitempty"`
	Type    Type   `json:"type"`
	// Risk is 0 (clean) to 100 (abusive), RiskUnknown without data
	Risk    int                `json:"risk"`
	Proxy   bool               `json:"proxy,omitempty"`
	VPN     bool               `json:"vpn,omitempty"`
	Tor     bool               `json:"tor,omitempty"`
	Abuser  bool               `json:"abuser,omitempty"`
	Unlock  map[Service]Unlock `json:"unlock,omitempty"`
	Tags    []Tag              `json:"tags"`
	Sources []string           `json:"sources"`
	Errors  map[string]string  `json:"errors,omitempty"`
	At      time.Time          `json:"checkedAt"`
	Cached  bool               `json:"cached,omitempty"`
}

// OK reports whether the probe learned the exit IP at all.
func (r Report) OK() bool { return r.IP != "" }

// HasTag reports whether the report carries tag.
func (r Report) HasTag(tag Tag) bool {
	for _, own := range r.Tags {
		if own == tag {
			return true
		}
	}
	return false
}

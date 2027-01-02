package ipaudit

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Keys are the owner's optional API keys; every source works without them
// or reports SkipNoKey. They travel in headers or queries of requests only,
// never in a Finding
type Keys struct {
	IPInfo          string `json:"ipinfo,omitempty"`
	IP2Location     string `json:"ip2location,omitempty"`
	ProxyCheck      string `json:"proxycheck,omitempty"`
	AbuseIPDB       string `json:"abuseipdb,omitempty"`
	ScamalyticsUser string `json:"scamalyticsUser,omitempty"`
	Scamalytics     string `json:"scamalytics,omitempty"`
	// Cloudflare is a Radar read token
	Cloudflare string `json:"cloudflare,omitempty"`
	// IPQualityScore is an IPQS API key, sent in the IPQS-KEY header
	IPQualityScore string `json:"ipqualityscore,omitempty"`
	// IPData is an ipdata.co API key
	IPData string `json:"ipdata,omitempty"`
}

// Env is what a source gets: the fetcher through the node, the exit IP the
// trace saw, the ASN earlier sources found (second phase only) and keys
type Env struct {
	Fetch Fetcher
	IP    string
	ASN   int
	Keys  Keys
	Now   func() time.Time
}

// Source is one evidence source. Phase 2 sources run after phase 1 and see
// Env.ASN
type Source struct {
	Name     string
	Phase    int
	Interval time.Duration
	// DailyCap is how many calls a day the owner's key may make, kept under
	// the provider's free tier; 0 is no cap. Keyless calls are not capped
	DailyCap int
	Collect  func(ctx context.Context, env Env, out *Notes) error
}

// Notes collects one source's findings
type Notes struct {
	env      Env
	source   string
	url      string
	findings []Finding
	seen     string
}

func newNotes(env Env, source string) *Notes { return &Notes{env: env, source: source} }

// At sets the re-check page for the findings added after it
func (n *Notes) At(page string) *Notes { n.url = page; return n }

// Saw records the exit address the source saw
func (n *Notes) Saw(ip string) { n.seen = strings.TrimSpace(ip) }

func (n *Notes) add(finding Finding) {
	finding.Source, finding.URL, finding.At = n.source, n.url, n.env.Now().UTC()
	n.findings = append(n.findings, finding)
}

// Info is context that moves no grade
func (n *Notes) Info(axis Axis, check Check, value, note string) {
	n.add(Finding{Axis: axis, Check: check, Value: value, Signal: SignalInfo, Note: note})
}

// Class is one network classification vote for the type verdict
func (n *Notes) Class(check Check, class NetClass, raw string) {
	if class == "" {
		return
	}
	n.add(Finding{Axis: AxisType, Check: check, Value: string(class), Signal: SignalInfo,
		Note: fmt.Sprintf("%s 分类: %s", checkLabel(check), raw)})
}

// Country records where the source locates the exit
func (n *Notes) Country(code string) {
	if code = strings.ToUpper(strings.TrimSpace(code)); len(code) == 2 {
		n.add(Finding{Axis: AxisType, Check: CheckGeoCountry, Value: code, Signal: SignalInfo, Note: "定位国家 " + code})
	}
}

// Good is a clean reputation or a passed guest test
func (n *Notes) Good(axis Axis, kind Kind, check Check, value, note string) {
	n.add(Finding{Axis: axis, Kind: kind, Check: check, Value: value, Signal: SignalGood, Note: note})
}

// Bad is a record against the exit that costs penalty quality points
func (n *Notes) Bad(axis Axis, kind Kind, check Check, value string, penalty int, note string) {
	n.add(Finding{Axis: axis, Kind: kind, Check: check, Value: value, Signal: SignalBad, Penalty: penalty, Note: note})
}

func checkLabel(check Check) string {
	if check == CheckASNUsage {
		return "ASN"
	}
	return "IP"
}

// getJSON reads one JSON answer; 429 is ErrRateLimited
func getJSON(ctx context.Context, env Env, address string, header http.Header, target any) error {
	answer, err := env.Fetch.Get(ctx, Request{URL: address, Header: header})
	if err != nil {
		return err
	}
	if answer.Status == http.StatusTooManyRequests {
		return ErrRateLimited
	}
	if answer.Status != http.StatusOK {
		return fmt.Errorf("answered %d", answer.Status)
	}
	if err := json.Unmarshal(answer.Body, target); err != nil {
		return fmt.Errorf("decode: %w", err)
	}
	return nil
}

// splitAS parses "AS15169 Google LLC"
func splitAS(value string) (int, string) {
	head, rest, _ := strings.Cut(strings.TrimSpace(value), " ")
	if !strings.HasPrefix(strings.ToUpper(head), "AS") {
		return 0, strings.TrimSpace(value)
	}
	number, err := strconv.Atoi(head[2:])
	if err != nil {
		return 0, strings.TrimSpace(value)
	}
	return number, strings.TrimSpace(rest)
}

// asnNote records the ASN and its holder
func (n *Notes) ASN(number int, org string) {
	if number > 0 {
		n.add(Finding{Axis: AxisASN, Check: CheckASN, Value: strconv.Itoa(number), Signal: SignalInfo,
			Note: strings.TrimSpace(fmt.Sprintf("AS%d %s", number, org))})
	}
}

// classOf normalizes the class words sources use
func classOf(word string) NetClass {
	switch strings.ToLower(strings.TrimSpace(word)) {
	case "hosting", "datacenter", "data center", "dch", "cdn", "ses", "vpn":
		return NetHosting
	case "isp", "isp/mob", "isp_proxy":
		return NetISP
	case "residential":
		return NetResidential
	case "mobile", "mob", "wireless", "cellular":
		return NetMobile
	case "business", "com", "org", "gov", "government", "mil", "banking":
		return NetBusiness
	case "education", "edu", "lib":
		return NetEducation
	}
	return ""
}

// withKey appends key=value to a URL when the key is set
func withKey(address, name, key string) string {
	if key == "" {
		return address
	}
	separator := "?"
	if strings.Contains(address, "?") {
		separator = "&"
	}
	return address + separator + name + "=" + url.QueryEscape(key)
}

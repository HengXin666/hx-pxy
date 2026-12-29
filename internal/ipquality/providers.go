package ipquality

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Provider answers what it knows about the exit IP of the fetcher's node.
// Providers are keyless; a provider that needs a key reads it from its own
// constructor argument, never from code.
type Provider interface {
	Name() string
	// Interval is the least time between two calls of this provider
	Interval() time.Duration
	Lookup(ctx context.Context, fetch Fetcher) (Facts, error)
}

const (
	traceV4URL  = "https://1.1.1.1/cdn-cgi/trace"
	traceV6URL  = "https://[2606:4700:4700::1111]/cdn-cgi/trace"
	ipinfoURL   = "https://ipinfo.io/json"
	ipAPIURL    = "http://ip-api.com/json/?fields=status,message,countryCode,city,isp,org,as,mobile,proxy,hosting,query"
	ipapiIsURL  = "https://api.ipapi.is/"
	traceSource = "cloudflare"
)

// DefaultProviders is the keyless set in merge priority order: a later
// provider only fills fields an earlier one left empty, flags are OR-ed.
func DefaultProviders() []Provider {
	return []Provider{IPAPIIs{}, IPAPI{}, IPInfo{}}
}

// Trace reads Cloudflare's trace page: the exit IP and its country.
func Trace(ctx context.Context, fetch Fetcher, url string) (ip, country string, err error) {
	answer, err := fetch.Get(ctx, url)
	if err != nil {
		return "", "", err
	}
	if answer.Status != 200 {
		return "", "", fmt.Errorf("trace answered %d", answer.Status)
	}
	values := parseTrace(answer.Body)
	if values["ip"] == "" {
		return "", "", fmt.Errorf("trace has no ip")
	}
	return values["ip"], strings.ToUpper(values["loc"]), nil
}

func parseTrace(body []byte) map[string]string {
	values := map[string]string{}
	scanner := bufio.NewScanner(bytes.NewReader(body))
	for scanner.Scan() {
		key, value, ok := strings.Cut(scanner.Text(), "=")
		if ok {
			values[strings.TrimSpace(key)] = strings.TrimSpace(value)
		}
	}
	return values
}

// IPInfo is ipinfo.io/json without a token: geo and "AS123 Org".
type IPInfo struct{}

func (IPInfo) Name() string            { return "ipinfo" }
func (IPInfo) Interval() time.Duration { return time.Second }

func (IPInfo) Lookup(ctx context.Context, fetch Fetcher) (Facts, error) {
	var answer struct {
		IP      string `json:"ip"`
		City    string `json:"city"`
		Country string `json:"country"`
		Org     string `json:"org"`
		Bogon   bool   `json:"bogon"`
	}
	if err := getJSON(ctx, fetch, ipinfoURL, &answer); err != nil {
		return Facts{}, err
	}
	asn, org := splitAS(answer.Org)
	return Facts{IP: answer.IP, City: answer.City, Country: strings.ToUpper(answer.Country), ASN: asn, Org: org, Risk: RiskUnknown}, nil
}

// IPAPI is ip-api.com's free endpoint (http only, 45 requests a minute).
type IPAPI struct{}

func (IPAPI) Name() string            { return "ip-api" }
func (IPAPI) Interval() time.Duration { return 1500 * time.Millisecond }

func (IPAPI) Lookup(ctx context.Context, fetch Fetcher) (Facts, error) {
	var answer struct {
		Status      string `json:"status"`
		Message     string `json:"message"`
		CountryCode string `json:"countryCode"`
		City        string `json:"city"`
		ISP         string `json:"isp"`
		Org         string `json:"org"`
		AS          string `json:"as"`
		Mobile      bool   `json:"mobile"`
		Proxy       bool   `json:"proxy"`
		Hosting     bool   `json:"hosting"`
		Query       string `json:"query"`
	}
	if err := getJSON(ctx, fetch, ipAPIURL, &answer); err != nil {
		return Facts{}, err
	}
	if answer.Status != "success" {
		return Facts{}, fmt.Errorf("ip-api: %s", answer.Message)
	}
	asn, org := splitAS(answer.AS)
	if org == "" {
		org = answer.ISP
	}
	return Facts{
		IP: answer.Query, Country: strings.ToUpper(answer.CountryCode), City: answer.City, ASN: asn, Org: org,
		Typed: true, Mobile: answer.Mobile, Proxy: answer.Proxy, Hosting: answer.Hosting, Risk: RiskUnknown,
	}, nil
}

// IPAPIIs is api.ipapi.is without a key (1000 requests a day per caller IP):
// datacenter, VPN, Tor and abuse flags and an abuser score.
type IPAPIIs struct{}

func (IPAPIIs) Name() string            { return "ipapi.is" }
func (IPAPIIs) Interval() time.Duration { return 2 * time.Second }

type ipapiIsNetwork struct {
	ASN         int    `json:"asn"`
	Name        string `json:"name"`
	Org         string `json:"org"`
	Type        string `json:"type"`
	AbuserScore string `json:"abuser_score"`
}

func (IPAPIIs) Lookup(ctx context.Context, fetch Fetcher) (Facts, error) {
	var answer struct {
		IP           string         `json:"ip"`
		Error        string         `json:"error"`
		IsMobile     bool           `json:"is_mobile"`
		IsDatacenter bool           `json:"is_datacenter"`
		IsTor        bool           `json:"is_tor"`
		IsProxy      bool           `json:"is_proxy"`
		IsVPN        bool           `json:"is_vpn"`
		IsAbuser     bool           `json:"is_abuser"`
		Company      ipapiIsNetwork `json:"company"`
		ASN          ipapiIsNetwork `json:"asn"`
		Location     struct {
			CountryCode string `json:"country_code"`
			City        string `json:"city"`
		} `json:"location"`
	}
	if err := getJSON(ctx, fetch, ipapiIsURL, &answer); err != nil {
		return Facts{}, err
	}
	if answer.IP == "" {
		return Facts{}, fmt.Errorf("ipapi.is: %s", firstNonEmpty(answer.Error, "no ip in answer"))
	}
	org := firstNonEmpty(answer.ASN.Org, answer.Company.Name)
	networkType := strings.ToLower(firstNonEmpty(answer.Company.Type, answer.ASN.Type))
	risk := max(abuserRisk(answer.Company.AbuserScore), abuserRisk(answer.ASN.AbuserScore))
	return Facts{
		IP: answer.IP, ASN: answer.ASN.ASN, Org: org,
		Country: strings.ToUpper(answer.Location.CountryCode), City: answer.Location.City,
		Typed: true, Mobile: answer.IsMobile, Datacenter: answer.IsDatacenter, Hosting: networkType == "hosting",
		Business: networkType == "business",
		Proxy:    answer.IsProxy, VPN: answer.IsVPN, Tor: answer.IsTor, Abuser: answer.IsAbuser,
		Risk: risk,
	}, nil
}

// abuserRisk maps ipapi.is "0.0039 (Low)" to 0..100 by its level word; the
// level is ipapi.is's own banding of the fraction.
func abuserRisk(score string) int {
	_, level, ok := strings.Cut(score, "(")
	if !ok {
		return RiskUnknown
	}
	switch strings.ToLower(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(level), ")"))) {
	case "very low":
		return 5
	case "low":
		return 15
	case "elevated":
		return 45
	case "high":
		return 70
	case "very high":
		return 90
	}
	return RiskUnknown
}

func getJSON(ctx context.Context, fetch Fetcher, url string, target any) error {
	answer, err := fetch.Get(ctx, url)
	if err != nil {
		return err
	}
	if answer.Status == 429 {
		return ErrRateLimited
	}
	if answer.Status != 200 {
		return fmt.Errorf("answered %d", answer.Status)
	}
	if err := json.Unmarshal(answer.Body, target); err != nil {
		return fmt.Errorf("decode: %w", err)
	}
	return nil
}

// splitAS parses "AS15169 Google LLC".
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

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

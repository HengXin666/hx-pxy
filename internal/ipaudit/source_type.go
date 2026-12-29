package ipaudit

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// Type sources: who holds the range and what kind of network each database
// thinks it is, at ASN level and IP level. An ASN label is an organization
// class, not proof of a home line; the verdict weighs both levels.

func ipinfoSource() Source {
	return Source{Name: "ipinfo", Phase: 1, Interval: time.Second, Collect: collectIPInfo}
}

func collectIPInfo(ctx context.Context, env Env, out *Notes) error {
	var answer struct {
		IP      string `json:"ip"`
		Country string `json:"country"`
		Org     string `json:"org"`
		Anycast *bool  `json:"anycast"`
		ASN     *struct {
			ASN  string `json:"asn"`
			Name string `json:"name"`
			Type string `json:"type"`
		} `json:"asn"`
		Privacy *struct {
			VPN     bool `json:"vpn"`
			Proxy   bool `json:"proxy"`
			Tor     bool `json:"tor"`
			Relay   bool `json:"relay"`
			Hosting bool `json:"hosting"`
		} `json:"privacy"`
	}
	if err := getJSON(ctx, env, withKey("https://ipinfo.io/json", "token", env.Keys.IPInfo), nil, &answer); err != nil {
		return err
	}
	out.Saw(answer.IP)
	out.At("https://ipinfo.io/" + answer.IP)
	out.Country(answer.Country)
	asn, org := splitAS(answer.Org)
	out.ASN(asn, org)
	if answer.Anycast != nil && *answer.Anycast {
		out.Info(AxisType, CheckAnycast, "true", "任播 (anycast) 地址, 常见于 CDN 与机房")
	}
	if answer.ASN != nil && answer.ASN.Type != "" {
		out.Class(CheckASNUsage, classOf(answer.ASN.Type), "AS type "+answer.ASN.Type)
	}
	if answer.Privacy == nil {
		return nil
	}
	privacy := answer.Privacy
	if privacy.Hosting {
		out.Class(CheckIPUsage, NetHosting, "privacy.hosting true")
	}
	flagPrivacy(out, privacy.VPN, privacy.Proxy, privacy.Tor, privacy.Relay)
	return nil
}

// flagPrivacy turns a source's anonymizer flags into one proxy-intel
// finding: being listed as a proxy is what risk controls act on.
func flagPrivacy(out *Notes, vpn, proxy, tor, relay bool) {
	switch {
	case tor:
		out.Bad(AxisReputation, KindProxyIntel, CheckPrivacy, "tor", 40, "被标为 Tor 出口")
	case vpn:
		out.Bad(AxisReputation, KindProxyIntel, CheckPrivacy, "vpn", 10, "被标为 VPN")
	case proxy:
		out.Bad(AxisReputation, KindProxyIntel, CheckPrivacy, "proxy", 10, "被标为代理")
	case relay:
		out.Info(AxisReputation, CheckPrivacy, "relay", "被标为中继 (如 iCloud Private Relay)")
	default:
		out.Good(AxisReputation, KindProxyIntel, CheckPrivacy, "none", "没有 VPN / 代理 / Tor 标记")
	}
}

func ip2locationSource() Source {
	return Source{Name: "ip2location", Phase: 1, Interval: 2 * time.Second, Collect: collectIP2Location}
}

func collectIP2Location(ctx context.Context, env Env, out *Notes) error {
	var answer struct {
		IP          string `json:"ip"`
		CountryCode string `json:"country_code"`
		ASN         string `json:"asn"`
		AS          string `json:"as"`
		IsProxy     *bool  `json:"is_proxy"`
		UsageType   string `json:"usage_type"`
		ASUsageType string `json:"as_usage_type"`
	}
	if err := getJSON(ctx, env, withKey("https://api.ip2location.io/", "key", env.Keys.IP2Location), nil, &answer); err != nil {
		return err
	}
	out.Saw(answer.IP)
	out.At("https://www.ip2location.com/demo/" + answer.IP)
	out.Country(answer.CountryCode)
	if answer.UsageType != "" {
		out.Class(CheckIPUsage, classOf(answer.UsageType), "usage_type "+answer.UsageType)
	}
	if answer.ASUsageType != "" {
		out.Class(CheckASNUsage, classOf(answer.ASUsageType), "as_usage_type "+answer.ASUsageType)
	}
	if answer.IsProxy != nil {
		flagPrivacy(out, false, *answer.IsProxy, false, false)
	}
	return nil
}

func ipapiIsSource() Source {
	return Source{Name: "ipapi.is", Phase: 1, Interval: 2 * time.Second, Collect: collectIPAPIIs}
}

type ipapiIsNetwork struct {
	ASN         int    `json:"asn"`
	Name        string `json:"name"`
	Org         string `json:"org"`
	Type        string `json:"type"`
	AbuserScore string `json:"abuser_score"`
}

func collectIPAPIIs(ctx context.Context, env Env, out *Notes) error {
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
		} `json:"location"`
	}
	if err := getJSON(ctx, env, "https://api.ipapi.is/", nil, &answer); err != nil {
		return err
	}
	if answer.IP == "" {
		return fmt.Errorf("no ip in answer %s", answer.Error)
	}
	out.Saw(answer.IP)
	out.At("https://api.ipapi.is/?q=" + answer.IP)
	out.Country(answer.Location.CountryCode)
	out.ASN(answer.ASN.ASN, firstNonEmpty(answer.ASN.Org, answer.ASN.Name))
	out.Class(CheckASNUsage, classOf(answer.ASN.Type), "asn.type "+answer.ASN.Type)
	switch {
	case answer.IsDatacenter:
		out.Class(CheckIPUsage, NetHosting, "is_datacenter true")
	case answer.IsMobile:
		out.Class(CheckIPUsage, NetMobile, "is_mobile true")
	default:
		out.Class(CheckIPUsage, classOf(answer.Company.Type), "company.type "+answer.Company.Type)
	}
	flagPrivacy(out, answer.IsVPN, answer.IsProxy, answer.IsTor, false)
	if answer.IsAbuser {
		out.Bad(AxisReputation, KindReports, CheckReports, "abuser", 25, "ipapi.is 标为滥用来源 (abuser)")
	}
	if score := firstNonEmpty(answer.Company.AbuserScore, answer.ASN.AbuserScore); score != "" {
		out.Info(AxisReputation, CheckRisk, score, "abuser_score "+score+" (网段级推断)")
	}
	return nil
}

func ipAPISource() Source {
	return Source{Name: "ip-api", Phase: 1, Interval: 1500 * time.Millisecond, Collect: collectIPAPI}
}

func collectIPAPI(ctx context.Context, env Env, out *Notes) error {
	var answer struct {
		Status      string `json:"status"`
		Message     string `json:"message"`
		CountryCode string `json:"countryCode"`
		AS          string `json:"as"`
		Mobile      bool   `json:"mobile"`
		Proxy       bool   `json:"proxy"`
		Hosting     bool   `json:"hosting"`
		Query       string `json:"query"`
	}
	const fields = "status,message,countryCode,as,mobile,proxy,hosting,query"
	if err := getJSON(ctx, env, "http://ip-api.com/json/?fields="+fields, nil, &answer); err != nil {
		return err
	}
	if answer.Status != "success" {
		return fmt.Errorf("%s", answer.Message)
	}
	out.Saw(answer.Query)
	out.At("https://ip-api.com/#" + answer.Query)
	out.Country(answer.CountryCode)
	asn, org := splitAS(answer.AS)
	out.ASN(asn, org)
	switch {
	case answer.Hosting:
		out.Class(CheckIPUsage, NetHosting, "hosting true")
	case answer.Mobile:
		out.Class(CheckIPUsage, NetMobile, "mobile true")
	}
	flagPrivacy(out, false, answer.Proxy, false, false)
	return nil
}

func ippureSource() Source {
	return Source{Name: "ippure", Phase: 1, Interval: 2 * time.Second, Collect: collectIPPure}
}

func collectIPPure(ctx context.Context, env Env, out *Notes) error {
	var answer struct {
		IP            string `json:"ip"`
		CountryCode   string `json:"countryCode"`
		FraudScore    *int   `json:"fraudScore"`
		IsResidential *bool  `json:"isResidential"`
		IsBroadcast   *bool  `json:"isBroadcast"`
	}
	if err := getJSON(ctx, env, "https://my.ippure.com/v1/info", nil, &answer); err != nil {
		return err
	}
	out.Saw(answer.IP)
	out.At("https://ippure.com/?ip=" + answer.IP)
	out.Country(answer.CountryCode)
	if answer.IsResidential != nil && *answer.IsResidential {
		out.Class(CheckIPUsage, NetResidential, "isResidential true")
	}
	if answer.IsBroadcast != nil {
		out.Info(AxisType, CheckBroadcast, fmt.Sprint(*answer.IsBroadcast), fmt.Sprintf("isBroadcast %v", *answer.IsBroadcast))
	}
	if answer.FraudScore != nil {
		out.Info(AxisReputation, CheckRisk, fmt.Sprint(*answer.FraudScore), fmt.Sprintf("fraudScore %d (商业模型推断, 不计分)", *answer.FraudScore))
	}
	return nil
}

// rdapHosts are the registries rdap.org redirects to; anything else is not
// followed.
var rdapHosts = []string{"rdap.arin.net", "rdap.db.ripe.net", "rdap.apnic.net", "rdap.lacnic.net", "rdap.afrinic.net"}

func rdapSource() Source {
	return Source{Name: "rdap", Phase: 1, Interval: time.Second, Collect: collectRDAP}
}

func collectRDAP(ctx context.Context, env Env, out *Notes) error {
	if env.IP == "" {
		return fmt.Errorf("no exit ip")
	}
	first, err := env.Fetch.Get(ctx, Request{URL: "https://rdap.org/ip/" + env.IP})
	if err != nil {
		return err
	}
	target := "https://rdap.org/ip/" + env.IP
	if first.Status >= 300 && first.Status < 400 {
		target = first.Location
		if !allowedRDAP(target) {
			return fmt.Errorf("rdap redirect to unknown host")
		}
	}
	var answer struct {
		Handle  string `json:"handle"`
		Name    string `json:"name"`
		Country string `json:"country"`
		Start   string `json:"startAddress"`
		End     string `json:"endAddress"`
	}
	if err := getJSON(ctx, env, target, nil, &answer); err != nil {
		return err
	}
	out.At(target)
	out.Info(AxisType, "registry.range", answer.Name, fmt.Sprintf("登记 %s %s (%s - %s)", answer.Handle, answer.Name, answer.Start, answer.End))
	if code := strings.ToUpper(strings.TrimSpace(answer.Country)); len(code) == 2 {
		out.Info(AxisType, CheckRegistryCountry, code, "登记国家 "+code)
	}
	return nil
}

func allowedRDAP(target string) bool {
	for _, host := range rdapHosts {
		if strings.HasPrefix(target, "https://"+host+"/") {
			return true
		}
	}
	return false
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

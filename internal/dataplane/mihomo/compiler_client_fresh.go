package mihomo

import (
	"fmt"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

// Fresh rules: Mainland China and private destinations go DIRECT by rule sets
// Mihomo refreshes daily (MetaCubeX/meta-rules-dat, rebuilt upstream every
// day), and the geo databases behind the profile's own GEOSITE / GEOIP rules
// update themselves; downloads take the fastest node (clientprofile/fetch_proxy.go).

const freshRulesBase = "https://github.com/MetaCubeX/meta-rules-dat/raw/meta/geo/"

// freshProviders are hx-pxy's rule providers, in rule order.
var freshProviders = []struct{ name, behavior, path, rule string }{
	{"hx-private", "domain", "geosite/private.mrs", "RULE-SET,hx-private,DIRECT"},
	{"hx-cn", "domain", "geosite/cn.mrs", "RULE-SET,hx-cn,DIRECT"},
	{"hx-cn-ip", "ipcidr", "geoip/cn.mrs", "RULE-SET,hx-cn-ip,DIRECT,no-resolve"},
}

// freshGeoURLs are the geo databases the profile's GEOSITE / GEOIP / ASN
// rules read, unless the profile names its own.
var freshGeoURLs = map[string]any{
	"geoip":   "https://github.com/MetaCubeX/meta-rules-dat/releases/download/latest/geoip.dat",
	"geosite": "https://github.com/MetaCubeX/meta-rules-dat/releases/download/latest/geosite.dat",
	"mmdb":    "https://github.com/MetaCubeX/meta-rules-dat/releases/download/latest/country.mmdb",
	"asn":     "https://github.com/MetaCubeX/meta-rules-dat/releases/download/latest/GeoLite2-ASN.mmdb",
}

// addFreshRules adds the fetch group and listener, the rule providers and
// their rules, and turns on the geo database refresh. rules and sources are
// the merged rules; the new rules go last, before the final MATCH, so every
// rule of the profile and its enhancements (an office domain sent to a VM,
// ad blocking) still wins and they only catch what nothing else matched.
/*
国内与私有地址直连规则每天自动更新, 下载走订阅里最快的节点
.agents/notes/implemented/feature/2026-12-19-client-fresh-rules.md
*/
func addFreshRules(document map[string]any, profile map[string]any, client clientprofile.Document,
	rules, sources []string, used []Endpoint, endpoints []Endpoint) ([]string, []string, []Endpoint, error) {
	via := "DIRECT"
	if len(listOf(profile["proxies"])) > 0 || len(asMap(profile["proxy-providers"])) > 0 {
		via = clientprofile.FetchGroup
		groups := listOf(document["proxy-groups"])
		for _, entry := range groups {
			if entryName(entry) == clientprofile.FetchGroup {
				return nil, nil, nil, ownedName("group", clientprofile.FetchGroup)
			}
		}
		// The fastest subscription node: include-all limited to the
		// profile's proxies and providers (compiler_client_include_all.go).
		fastest, err := limitIncludeAll(map[string]any{
			"name": clientprofile.FetchGroup, "type": "url-test", "hidden": true, "include-all": true,
			"exclude-type": "Direct|Reject", "url": "https://www.gstatic.com/generate_204",
			"interval": 600, "tolerance": 50, "lazy": false,
		}, profileIncludeScope(document, profile))
		if err != nil {
			return nil, nil, nil, err
		}
		document["proxy-groups"] = append(groups, fastest)
	}
	if port := client.Ports.Fetch; port > 0 {
		var err error
		if endpoints, err = addFetchListener(document, via, port, used, endpoints); err != nil {
			return nil, nil, nil, err
		}
	}
	providers := asMap(document["rule-providers"])
	merged := make(map[string]any, len(providers)+len(freshProviders))
	for key, value := range providers {
		merged[key] = value
	}
	fresh := make([]string, 0, len(freshProviders))
	for _, provider := range freshProviders {
		if _, taken := merged[provider.name]; taken {
			return nil, nil, nil, ownedName("rule provider", provider.name)
		}
		merged[provider.name] = map[string]any{
			"type": "http", "behavior": provider.behavior, "format": "mrs", "interval": 86400,
			"url": freshRulesBase + provider.path, "path": "./ruleset/" + provider.name + ".mrs", "proxy": via,
		}
		fresh = append(fresh, provider.rule)
	}
	document["rule-providers"] = merged
	if _, set := profile["geo-auto-update"]; !set {
		document["geo-auto-update"] = true
	}
	if _, set := profile["geo-update-interval"]; !set {
		document["geo-update-interval"] = 24
	}
	if _, set := profile["geox-url"]; !set {
		document["geox-url"] = freshGeoURLs
	}
	at := freshRulesAt(rules, sources)
	outRules := append(append(append(make([]string, 0, len(rules)+len(fresh)), rules[:at]...), fresh...), rules[at:]...)
	outSources := make([]string, 0, len(outRules))
	outSources = append(outSources, sources[:at]...)
	for range fresh {
		outSources = append(outSources, clientprofile.SourceClient)
	}
	outSources = append(outSources, sources[at:]...)
	return outRules, outSources, endpoints, nil
}

func addFetchListener(document map[string]any, via string, port int, used, endpoints []Endpoint) ([]Endpoint, error) {
	if port > 65535 {
		return nil, fmt.Errorf("client fetch port %d is out of range", port)
	}
	for _, endpoint := range append(append([]Endpoint{}, used...), endpoints...) {
		if endpoint.Port == port {
			return nil, fmt.Errorf("client fetch port %d is already used by %q", port, endpoint.Name)
		}
	}
	listeners := listOf(document["listeners"])
	for _, entry := range listeners {
		if entryName(entry) == clientprofile.FetchGroup {
			return nil, ownedName("listener", clientprofile.FetchGroup)
		}
	}
	document["listeners"] = append(listeners, map[string]any{
		"name": clientprofile.FetchGroup, "type": "mixed", "listen": "127.0.0.1", "port": port,
		"udp": false, "proxy": via,
	})
	return append(endpoints, Endpoint{
		ID: "client-fetch", Name: "client fetch", Kind: "mixed", BindAddress: "127.0.0.1", Port: port,
	}), nil
}

// freshRulesAt is the index of the final MATCH, or the end.
func freshRulesAt(rules, _ []string) int {
	if count := len(rules); count > 0 && isTerminalRule(rules[count-1]) {
		return count - 1
	}
	return len(rules)
}

func ownedName(kind, name string) error {
	return clientprofile.NameConflict(fmt.Errorf("profile %s %q uses a name hx-pxy owns", kind, name))
}

func asMap(value any) map[string]any {
	mapped, _ := value.(map[string]any)
	return mapped
}

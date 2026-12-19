package mihomo

import (
	"maps"
	"slices"
	"strings"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

// The client TUN bypass (clientprofile.TUNBypass) makes listed traffic leave
// by the physical NIC with the NIC's source address. Inside the document:
// a bypass domain resolves to its real address instead of a fake-ip one, its
// connections that still reach the TUN go DIRECT, bypass prefixes stay off
// the TUN routes, and bypass users skip them. The route keeper
// (tun_bypass_routes.go) adds the ip rules that keep the real addresses off
// the TUN, which is what keeps the source address the NIC's.

// prependTUNBypassRules puts a DIRECT rule for each bypass domain at the very
// start of the rules, keeping sources parallel to rules.
func prependTUNBypassRules(rules, sources, domains []string) ([]string, []string) {
	if len(domains) == 0 {
		return rules, sources
	}
	nextRules := make([]string, 0, len(domains)+len(rules))
	nextSources := make([]string, 0, len(domains)+len(sources))
	for _, domain := range domains {
		nextRules = append(nextRules, "DOMAIN-SUFFIX,"+domain+",DIRECT")
		nextSources = append(nextSources, clientprofile.SourceClient)
	}
	return append(nextRules, rules...), append(nextSources, sources...)
}

// applyTUNBypass edits the dns and tun sections applyClientOverrides wrote
// for a TUN that is on.
func applyTUNBypass(document map[string]any, bypass clientprofile.TUNBypass) {
	if len(bypass.Domains) > 0 {
		dns, _ := document["dns"].(map[string]any)
		dns = maps.Clone(dns)
		if dns == nil {
			dns = map[string]any{"enable": true}
		}
		dns["fake-ip-filter"] = bypassFakeIPFilter(dns["fake-ip-filter-mode"], dns["fake-ip-filter"], bypass.Domains)
		document["dns"] = dns
	}
	tun, ok := document["tun"].(map[string]any)
	if !ok {
		return
	}
	if len(bypass.CIDRs) > 0 {
		excludes, _ := tun["route-exclude-address"].([]string)
		tun["route-exclude-address"] = appendMissing(slices.Clone(excludes), bypass.CIDRs)
	}
	if len(bypass.UIDs) > 0 {
		uids, _ := tun["exclude-uid"].([]int)
		uids = slices.Clone(uids)
		for _, uid := range bypass.UIDs {
			if !slices.Contains(uids, uid) {
				uids = append(uids, uid)
			}
		}
		tun["exclude-uid"] = uids
	}
}

// bypassFakeIPFilter adds the bypass domains to the profile's fake-ip-filter
// so they resolve to real addresses. In blacklist mode (the default) an entry
// "+.<domain>" means real address; in rule mode the first matching entry
// decides, so "DOMAIN-SUFFIX,<domain>,real-ip" goes first; in whitelist mode
// every unlisted domain already gets a real address, so nothing is added.
func bypassFakeIPFilter(mode, current any, domains []string) []any {
	existing := listOf(current)
	switch strings.ToLower(strings.TrimSpace(asString(mode))) {
	case "whitelist":
		return existing
	case "rule":
		head := make([]any, 0, len(domains)+len(existing))
		for _, domain := range domains {
			head = append(head, "DOMAIN-SUFFIX,"+domain+",real-ip")
		}
		return append(head, existing...)
	}
	out := slices.Clone(existing)
	for _, domain := range domains {
		entry := "+." + domain
		if !slices.ContainsFunc(out, func(item any) bool { return asString(item) == entry }) {
			out = append(out, entry)
		}
	}
	return out
}

func appendMissing(list, extra []string) []string {
	for _, item := range extra {
		if !slices.Contains(list, item) {
			list = append(list, item)
		}
	}
	return list
}

func asString(value any) string {
	text, _ := value.(string)
	return text
}

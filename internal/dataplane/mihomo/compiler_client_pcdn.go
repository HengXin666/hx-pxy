package mihomo

import (
	_ "embed"
	"slices"
	"strings"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

// pcdnList is the built-in PCDN / P2P list, one classical rule per line.
//
//go:embed pcdn.list
var pcdnList string

// pcdnProvider is the inline rule set the list compiles to.
const pcdnProvider = "hx-pcdn"

// pcdnRule rejects the list at once: under TUN a dead PCDN edge is otherwise
// accepted locally and then dialed DIRECT, so a player waits on a connection
// that never answers instead of falling back to the normal CDN.
const pcdnRule = "RULE-SET," + pcdnProvider + ",REJECT"

// pcdnPayload is the list without comments and blank lines.
var pcdnPayload = func() []string {
	var payload []string
	for _, line := range strings.Split(pcdnList, "\n") {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			payload = append(payload, line)
		}
	}
	return payload
}()

// addPCDNBlock adds the hx-pcdn rule set and its REJECT rule right after the
// leading client rules (process, TUN bypass and inbound-scoped rules), so it
// wins over every rule of the profile and its enhancements, including their
// DIRECT rules for the same video sites. Off, the document is unchanged.
/*
屏蔽 PCDN: 内置名单编译成 inline 规则集, 在订阅与增强规则之前 REJECT; 默认开
.agents/notes/implemented/feature/2026-12-30-client-block-pcdn.md
*/
func addPCDNBlock(document map[string]any, client clientprofile.Document, rules, sources []string) ([]string, []string, error) {
	if !client.BlockPCDN {
		return rules, sources, nil
	}
	providers := asMap(document["rule-providers"])
	if _, taken := providers[pcdnProvider]; taken {
		return nil, nil, ownedName("rule provider", pcdnProvider)
	}
	merged := make(map[string]any, len(providers)+1)
	for key, value := range providers {
		merged[key] = value
	}
	merged[pcdnProvider] = map[string]any{"type": "inline", "behavior": "classical", "payload": slices.Clone(pcdnPayload)}
	document["rule-providers"] = merged
	at := 0
	for at < len(sources) && at < len(rules) && sources[at] == clientprofile.SourceClient && !isTerminalRule(rules[at]) {
		at++
	}
	return slices.Insert(slices.Clone(rules), at, pcdnRule), slices.Insert(slices.Clone(sources), at, clientprofile.SourceClient), nil
}

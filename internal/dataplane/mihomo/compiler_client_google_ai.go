package mihomo

import (
	_ "embed"
	"slices"
	"strings"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
	"github.com/HengXin666/hx-pxy/internal/ipaudit"
)

// googleAIList is the built-in Google AI list, one classical rule per line.
//
//go:embed google-ai.list
var googleAIList string

// googleAIName names both the inline rule set and the hidden url-test group
// the list goes to.
const googleAIName = "hx-google-ai"

const googleAIRule = "RULE-SET," + googleAIName + "," + googleAIName

// googleAIHealthURL is what the group's health check asks through each member.
const googleAIHealthURL = "https://www.gstatic.com/generate_204"

var googleAIPayload = func() []string {
	var payload []string
	for _, line := range strings.Split(googleAIList, "\n") {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			payload = append(payload, line)
		}
	}
	return payload
}()

// addGoogleAIRoute sends the Google AI list to a hidden url-test group over
// the Gemini class's members, right after the leading client rules, so a
// profile's catch-all Google rule cannot send Code Assist to an exit Google
// places in an unsupported region. With the route off, or the class group
// absent or holding only REJECT, the document is unchanged and the profile's
// rules decide as before.
/*
Google AI 分流: 内置名单在订阅规则之前指向 Gemini 可用 组成员的 url-test 组; 组为空时不加
.agents/notes/implemented/feature/2027-01-01-google-ai-route.md
*/
func addGoogleAIRoute(document map[string]any, client clientprofile.Document, rules, sources []string) ([]string, []string, error) {
	if !client.RouteGoogleAI {
		return rules, sources, nil
	}
	groups := listOf(document["proxy-groups"])
	var members map[string]any
	for _, entry := range groups {
		name := entryName(entry)
		if name == googleAIName {
			return nil, nil, ownedName("proxy group", googleAIName)
		}
		if class, ok := entry.(map[string]any); ok && name == ipaudit.GeminiGroup {
			members = class
		}
	}
	group, ok := googleAIGroup(members)
	if !ok {
		return rules, sources, nil
	}
	providers := asMap(document["rule-providers"])
	if _, taken := providers[googleAIName]; taken {
		return nil, nil, ownedName("rule provider", googleAIName)
	}
	merged := make(map[string]any, len(providers)+1)
	for key, value := range providers {
		merged[key] = value
	}
	merged[googleAIName] = map[string]any{"type": "inline", "behavior": "classical", "payload": slices.Clone(googleAIPayload)}
	document["rule-providers"] = merged
	document["proxy-groups"] = append(slices.Clone(groups), group)
	at := 0
	for at < len(sources) && at < len(rules) && sources[at] == clientprofile.SourceClient && !isTerminalRule(rules[at]) {
		at++
	}
	return slices.Insert(slices.Clone(rules), at, googleAIRule), slices.Insert(slices.Clone(sources), at, clientprofile.SourceClient), nil
}

// googleAIGroup is the url-test group over the class group's members: its
// inline proxies, or the same provider filter; false when it has none.
func googleAIGroup(class map[string]any) (map[string]any, bool) {
	if class == nil {
		return nil, false
	}
	group := map[string]any{
		"name": googleAIName, "type": "url-test", "hidden": true, "url": googleAIHealthURL,
		"expected-status": 204, "interval": 300, "tolerance": 50, "lazy": true,
	}
	proxies := []any{}
	for _, member := range listOf(class["proxies"]) {
		if name, _ := member.(string); name != "" && name != "REJECT" {
			proxies = append(proxies, name)
		}
	}
	if len(proxies) > 0 {
		group["proxies"] = proxies
	}
	if filter, _ := class["filter"].(string); filter != "" && class["include-all-providers"] == true {
		group["include-all-providers"], group["filter"] = true, filter
	}
	_, filtered := group["filter"]
	return group, len(proxies) > 0 || filtered
}

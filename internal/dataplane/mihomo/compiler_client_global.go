package mihomo

import "github.com/HengXin666/hx-pxy/internal/clientprofile"

// globalGroup is the GLOBAL the client document carries. Without one Mihomo
// builds GLOBAL from every proxy and group of the document, which on the
// desktop daemon also holds the server's thousands of hx-node-* proxies; this
// lists what a person picks from instead: DIRECT, REJECT, the profile's
// groups, the server's egress groups as whole groups, then the profile's own
// proxies without the info placeholders a subscription adds.
/*
客户端文档写显式 GLOBAL: 订阅组, 出口组 (整组), 订阅节点; 不放服务端 hx-node 与占位节点
.agents/notes/implemented/feature/2027-01-01-client-global-slim.md
*/
func globalGroup(profile map[string]any, profileGroups, egressGroups []string) map[string]any {
	members := []any{"DIRECT", "REJECT"}
	seen := map[string]bool{"DIRECT": true, "REJECT": true}
	add := func(name string) {
		if name == "" || seen[name] {
			return
		}
		seen[name] = true
		members = append(members, name)
	}
	for _, name := range profileGroups {
		add(name)
	}
	for _, name := range egressGroups {
		add(name)
	}
	for _, entry := range listOf(profile["proxies"]) {
		if name := entryName(entry); !clientprofile.PlaceholderNode(name) {
			add(name)
		}
	}
	return map[string]any{"name": "GLOBAL", "type": "select", "proxies": members}
}

// egressGroupNames are the control plane's own groups a person may pick as a
// whole: every visible group of the server document.
func egressGroupNames(hxGroups []map[string]any) []string {
	names := []string{}
	for _, group := range hxGroups {
		name := entryName(group)
		if name == "" || truthy(group["hidden"]) || clientprofile.HiddenGroup(name) {
			continue
		}
		names = append(names, name)
	}
	return names
}

// profileDefinesGlobal is true when the subscription brought its own GLOBAL,
// which then stays as written.
func profileDefinesGlobal(profileGroups []string) bool {
	for _, name := range profileGroups {
		if name == "GLOBAL" {
			return true
		}
	}
	return false
}

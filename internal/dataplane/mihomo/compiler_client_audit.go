package mihomo

import (
	"fmt"
	"strconv"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

// The automatic IP audit's slots (clientprofile/ip_audit_slots.go): per
// port in Ports.Audit a hidden select group with every proxy and a loopback
// mixed listener that sends its traffic straight to it, like the probe

// addClientAudit appends the slot groups and listeners and returns the
// endpoints with their ports
/*
自动 IP 质量分类: 按出口去重的后台验货, 五个分类组, 标签变了才重建
.agents/notes/implemented/feature/2026-12-30-ip-auto-class.md
*/
func addClientAudit(document map[string]any, client clientprofile.Document, hxEndpoints, endpoints []Endpoint) ([]Endpoint, error) {
	if !client.Ports.Audit.On() {
		return endpoints, nil
	}
	used := map[int]string{}
	for _, endpoint := range append(append([]Endpoint{}, hxEndpoints...), endpoints...) {
		used[endpoint.Port] = endpoint.Name
	}
	groups, listeners := listOf(document["proxy-groups"]), listOf(document["listeners"])
	owned := map[string]bool{}
	for index := range client.Ports.Audit {
		owned[clientprofile.AuditGroup(index)] = true
	}
	for _, entry := range append(append([]any{}, groups...), listeners...) {
		if owned[entryName(entry)] {
			return nil, clientprofile.NameConflict(fmt.Errorf("profile entry %q uses a name hx-pxy owns", entryName(entry)))
		}
	}
	for index, port := range client.Ports.Audit {
		if port <= 0 || port > 65535 {
			return nil, fmt.Errorf("client audit port %d is out of range", port)
		}
		if name, taken := used[port]; taken {
			return nil, fmt.Errorf("client audit port %d is already used by %q", port, name)
		}
		name := clientprofile.AuditGroup(index)
		used[port] = name
		groups = append(groups, map[string]any{
			"name": name, "type": "select", "hidden": true, "include-all": true, "proxies": []any{"DIRECT"},
		})
		listeners = append(listeners, map[string]any{
			"name": name, "type": "mixed", "listen": "127.0.0.1", "port": port, "udp": false, "proxy": name,
		})
		endpoints = append(endpoints, Endpoint{
			ID: "client-audit-" + strconv.Itoa(index+1), Name: "client audit " + strconv.Itoa(index+1), Kind: "mixed",
			BindAddress: "127.0.0.1", Port: port,
		})
	}
	document["proxy-groups"], document["listeners"] = groups, listeners
	return endpoints, nil
}

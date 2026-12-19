package mihomo

import (
	"fmt"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

// The client probe (clientprofile/probe.go): a hidden select group with every
// proxy and a loopback mixed listener that sends its traffic straight to that
// group, bypassing the rules. Added only once a test allocated the port.
// See .agents/notes/implemented/feature/2026-12-19-client-tests-and-rule-groups.md.

// addClientProbe appends the probe group and listener to the merged document
// and returns the endpoints with the probe port, so the manager checks it
// like any listener.
func addClientProbe(document map[string]any, client clientprofile.Document, hxEndpoints, endpoints []Endpoint) ([]Endpoint, error) {
	port := client.Ports.Probe
	if port <= 0 {
		return endpoints, nil
	}
	if port > 65535 {
		return nil, fmt.Errorf("client probe port %d is out of range", port)
	}
	for _, endpoint := range append(append([]Endpoint{}, hxEndpoints...), endpoints...) {
		if endpoint.Port == port {
			return nil, fmt.Errorf("client probe port %d is already used by %q", port, endpoint.Name)
		}
	}
	groups := listOf(document["proxy-groups"])
	for _, entry := range groups {
		if entryName(entry) == clientprofile.ProbeGroup {
			return nil, clientprofile.NameConflict(fmt.Errorf("profile group %q uses a name hx-pxy owns", clientprofile.ProbeGroup))
		}
	}
	listeners := listOf(document["listeners"])
	for _, entry := range listeners {
		if entryName(entry) == clientprofile.ProbeGroup {
			return nil, clientprofile.NameConflict(fmt.Errorf("profile listener %q uses a name hx-pxy owns", clientprofile.ProbeGroup))
		}
	}
	document["proxy-groups"] = append(groups, map[string]any{
		"name": clientprofile.ProbeGroup, "type": "select", "hidden": true,
		"include-all": true, "proxies": []any{"DIRECT"},
	})
	document["listeners"] = append(listeners, map[string]any{
		"name": clientprofile.ProbeGroup, "type": "mixed", "listen": "127.0.0.1", "port": port,
		"udp": false, "proxy": clientprofile.ProbeGroup,
	})
	return append(endpoints, Endpoint{
		ID: "client-probe", Name: "client probe", Kind: "mixed", BindAddress: "127.0.0.1", Port: port,
	}), nil
}

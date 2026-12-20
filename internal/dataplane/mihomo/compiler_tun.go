package mihomo

import (
	"fmt"
	"github.com/HengXin666/hx-pxy/internal/store"
	"github.com/HengXin666/hx-pxy/internal/systemsettings"
)

const managedTUNDevice = "hx-pxy-tun"

// The client TUN leaves local virtual machines alone: libvirt's NAT bridges
// forward guest traffic straight out of the physical interface, and
// libvirt's dnsmasq resolves for the guests as nobody (65534).
var clientTUNExcludedInterfaces = []string{"virbr0", "virbr1", "virbr2", "virbr3"}

const clientTUNExcludedUID = 65534

// Mihomo's auto-route defaults to policy table 2022 and ip rules 9000-9010,
// the same as every other Mihomo based client (Clash Verge's core). Two TUNs
// on those defaults share one table, and the one that stops deletes every
// rule in 9000-9010, the other's included. hx-pxy's TUN uses its own table
// and rule range; the TUN bypass rules at 8990 stay ahead of it. Field
// names: mihomo config/config.go RawTun (v1.19), defaults: sing-tun tun.go.
const (
	managedTUNRouteTable = 2468
	managedTUNRuleIndex  = 9100
)

// withManagedTUNRouting adds hx-pxy's own policy routing table and rule
// range to an enabled TUN block.
func withManagedTUNRouting(block map[string]any) map[string]any {
	block["iproute2-table-index"] = managedTUNRouteTable
	block["iproute2-rule-index"] = managedTUNRuleIndex
	return block
}

// Only the TUN inbound uses this default route; dedicated services keep theirs.
/*
Mihomo owns an explicitly enabled TUN
.agents/notes/implemented/feature/2026-10-14-managed-tun.md
*/
func compileTUN(settings systemsettings.Settings, groups []store.ProxyGroupRecord) (map[string]any, string, error) {
	if settings.TUN == nil || !settings.TUN.Enabled {
		return map[string]any{"enable": false}, "", nil
	}
	groupName := ""
	for _, group := range groups {
		if group.ID == settings.TUN.ProxyGroupID && group.Enabled {
			groupName = group.Name
		}
	}
	if groupName == "" {
		return nil, "", fmt.Errorf("TUN proxy group is missing or disabled")
	}
	return withManagedTUNRouting(map[string]any{
		"enable": true, "device": managedTUNDevice, "stack": "mixed",
		"auto-route": true, "auto-detect-interface": true, "strict-route": false,
		"auto-redirect": false, "dns-hijack": []string{"any:53"},
		"route-exclude-address": []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "127.0.0.0/8", "169.254.0.0/16", "fc00::/7", "fe80::/10", "::1/128"},
	}), "IN-TYPE,TUN," + groupName, nil
}

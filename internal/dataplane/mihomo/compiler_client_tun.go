package mihomo

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// clientTUNMTU is the TUN MTU unless the profile sets one: sing-tun's own
// default is 9000, which leaves every proxied packet to the outbound to
// split; Clash Verge defaults to 1500 too.
const clientTUNMTU = 1500

// clientTUNDefaults are the values the client TUN takes unless the profile
// sets them, those of Clash Verge's TUN: the system stack keeps the process
// lookup on UDP too, which mixed (UDP through gvisor) loses, so PROCESS-NAME
// rules hold for QUIC as well.
func clientTUNDefaults() map[string]any {
	return map[string]any{
		"stack": "system", "mtu": clientTUNMTU, "auto-redirect": false,
	}
}

// clientTUNBlock builds the enabled client TUN from the profile's tun
// section. hx-pxy owns what makes the TUN its own and keeps it apart from
// other TUNs: enable, device, auto-route, auto-detect-interface (the egress
// follows the default interface through it), strict-route (off: the TUN
// bypass rules at priority 8990, sockets bound to the NIC's address and the
// excluded VM/LAN paths only work while traffic may leave outside the TUN)
// and the iproute2-* table and rule range. auto-redirect is the profile's:
// without route-address-set its nftables output chain only redirects what
// the ip rules already route to the TUN, so all of those keep working.
// The exclude lists are the union of the profile's and
// hx-pxy's, so the LAN, local VMs and libvirt's dnsmasq stay off the TUN
// whatever the profile says, and dns-hijack always holds any:53. Every
// other key (mtu, stack, auto-redirect, inet6-address, route-address ...)
// is the profile's, with clientTUNDefaults where it is silent.
/*
客户端 TUN 只覆盖 hx-pxy 必须拥有的键, 其余沿用 profile, 默认 MTU 1500
.agents/notes/implemented/bug-fix/2026-12-20-client-tun-keeps-profile-keys.md
*/
func clientTUNBlock(profileTUN any, rules []string) map[string]any {
	profile, _ := profileTUN.(map[string]any)
	block := clientTUNDefaults()
	for key, value := range profile {
		if strings.HasPrefix(key, "iproute2-") {
			continue
		}
		block[key] = value
	}
	maps.Copy(block, map[string]any{
		"enable": true, "device": managedTUNDevice, "auto-route": true, "auto-detect-interface": true,
		"strict-route": false,
	})
	block["dns-hijack"] = appendMissing(stringList(profile["dns-hijack"]), []string{"any:53"})
	block["route-exclude-address"] = appendMissing(tunRouteExcludes(rules), stringList(profile["route-exclude-address"]))
	// Local VMs keep their own path to the network: traffic forwarded from
	// libvirt bridges skips the TUN routes, and so do the DNS lookups that
	// libvirt's dnsmasq (running as nobody) makes for the guests, so guests
	// get real addresses instead of fake-ip ones they could not reach.
	block["exclude-interface"] = appendMissing(append([]string{}, clientTUNExcludedInterfaces...), stringList(profile["exclude-interface"]))
	block["exclude-uid"] = appendMissingInts([]int{clientTUNExcludedUID}, intList(profile["exclude-uid"]))
	return withManagedTUNRouting(block)
}

// stringList reads a YAML list of scalars as trimmed strings.
func stringList(value any) []string {
	out := make([]string, 0)
	for _, item := range listOf(value) {
		if text := strings.TrimSpace(fmt.Sprint(item)); text != "" {
			out = append(out, text)
		}
	}
	return out
}

// intList reads a YAML list of integers; an entry that is not one is
// left out, Mihomo would reject the document for it.
func intList(value any) []int {
	if ints, ok := value.([]int); ok {
		return append([]int{}, ints...)
	}
	out := make([]int, 0)
	for _, item := range listOf(value) {
		if number, err := strconv.Atoi(strings.TrimSpace(fmt.Sprint(item))); err == nil {
			out = append(out, number)
		}
	}
	return out
}

func appendMissingInts(list, extra []int) []int {
	for _, item := range extra {
		if !slices.Contains(list, item) {
			list = append(list, item)
		}
	}
	return list
}

package mihomo

import (
	"fmt"
	"slices"
	"testing"
)

// The profile's tun section survives the client TUN: its mtu, stack,
// inet6-address and route-exclude-address stay, hx-pxy's owned keys win and
// the exclude lists are the union (#51 R18).
func TestClientTUNKeepsTheProfileTUNKeys(t *testing.T) {
	document := clientTestDocument()
	document.Config["tun"] = map[string]any{
		"enable": false, "device": "Meta", "auto-route": false, "auto-detect-interface": false,
		"mtu": 1400, "stack": "gvisor", "strict-route": true, "auto-redirect": true,
		"inet6-address":         []any{"fdfe:dcba:9876::1/126"},
		"route-exclude-address": []any{"100.64.0.0/10", "192.168.0.0/16"},
		"exclude-interface":     []any{"tailscale0"},
		"exclude-uid":           []any{1000, 65534},
		"dns-hijack":            []any{"tcp://any:53"},
		"iproute2-table-index":  2022, "iproute2-rule-index": 9000,
	}
	got, compiled := compileFresh(t, document)
	tun := got["tun"].(map[string]any)
	if tun["enable"] != true || tun["device"] != managedTUNDevice || tun["auto-route"] != true ||
		tun["auto-detect-interface"] != true || compiled.TUNDevice != managedTUNDevice {
		t.Fatalf("owned keys = %v, want hx-pxy's", tun)
	}
	assertOwnTUNRouting(t, tun)
	if tun["mtu"] != 1400 || tun["stack"] != "gvisor" || tun["auto-redirect"] != true || tun["strict-route"] != false {
		t.Fatalf("mtu/stack/auto-redirect/strict-route = %v/%v/%v/%v, want the profile's mtu, stack and auto-redirect, strict-route kept off",
			tun["mtu"], tun["stack"], tun["auto-redirect"], tun["strict-route"])
	}
	if fmt.Sprint(tun["inet6-address"]) != "[fdfe:dcba:9876::1/126]" {
		t.Fatalf("inet6-address = %v, want the profile's", tun["inet6-address"])
	}
	excludes := toStringList(tun["route-exclude-address"])
	for _, want := range []string{"100.64.0.0/10", "10.0.0.0/8", "192.168.0.0/16"} {
		if !slices.Contains(excludes, want) {
			t.Fatalf("route-exclude-address = %v, missing %s", excludes, want)
		}
	}
	if len(slices.Compact(slices.Sorted(slices.Values(excludes)))) != len(excludes) {
		t.Fatalf("route-exclude-address = %v, duplicate entry", excludes)
	}
	if interfaces := toStringList(tun["exclude-interface"]); !slices.Contains(interfaces, "virbr0") || !slices.Contains(interfaces, "tailscale0") {
		t.Fatalf("exclude-interface = %v, want the union", interfaces)
	}
	if uids := fmt.Sprint(tun["exclude-uid"]); uids != "[65534 1000]" {
		t.Fatalf("exclude-uid = %v, want [65534 1000]", uids)
	}
	if hijack := toStringList(tun["dns-hijack"]); !slices.Contains(hijack, "any:53") || !slices.Contains(hijack, "tcp://any:53") {
		t.Fatalf("dns-hijack = %v, want the union", hijack)
	}
	validateWithMihomo(t, compiled.YAML)
}

// Without a tun section the client TUN runs like Clash Verge's: the system
// stack, whose UDP keeps the process lookup that PROCESS-NAME rules need,
// MTU 1500, auto-redirect and strict-route off.
func TestClientTUNDefaultsMatchClashVerge(t *testing.T) {
	got, compiled := compileFresh(t, clientTestDocument())
	tun := got["tun"].(map[string]any)
	if tun["mtu"] != clientTUNMTU || clientTUNMTU != 1500 || tun["stack"] != "system" || tun["auto-redirect"] != false || tun["strict-route"] != false {
		t.Fatalf("tun = %v, want mtu 1500, stack system, auto-redirect and strict-route off", tun)
	}
	if _, set := clientTestDocument().Config["tun"]; set {
		t.Fatal("fixture grew a tun section")
	}
	validateWithMihomo(t, compiled.YAML)
}

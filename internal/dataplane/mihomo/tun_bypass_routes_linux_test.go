//go:build linux

package mihomo

import (
	"context"
	"net/netip"
	"testing"
)

func TestFIBRuleEncodingRoundTrips(t *testing.T) {
	for _, dst := range []string{"203.0.113.10/32", "2001:db8::10/128"} {
		rule := fibRule{Dst: netip.MustParsePrefix(dst), Priority: tunBypassRulePriority, Protocol: tunBypassRuleProtocol, Table: tunBypassMainTable}
		got, ok := parseFIBRule(encodeFIBRule(rule))
		if !ok || got != rule || !got.ours() {
			t.Fatalf("round trip of %+v = %+v, %v", rule, got, ok)
		}
	}
}

// TestNetlinkRuleDump reads the real rule table: a dump needs no privilege,
// and the kernel always has the main and default table rules.
func TestNetlinkRuleDump(t *testing.T) {
	rules, err := netlinkRuleTable{}.List(context.Background())
	if err != nil {
		t.Skipf("netlink unavailable here: %v", err)
	}
	main := false
	for _, rule := range rules {
		if rule.Table == tunBypassMainTable && rule.Priority == 32766 {
			main = true
		}
	}
	if !main {
		t.Fatalf("rules = %+v, want the kernel's lookup main rule at 32766", rules)
	}
}

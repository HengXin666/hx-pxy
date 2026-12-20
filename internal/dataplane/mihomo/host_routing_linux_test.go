//go:build linux

package mihomo

import (
	"encoding/binary"
	"net/netip"
	"testing"

	"golang.org/x/sys/unix"
)

func TestParsePolicyRouteReadsTableDestinationAndInterface(t *testing.T) {
	header := []byte{unix.AF_INET, 10, 0, 0, unix.RT_TABLE_COMPAT, 0, 0, unix.RTN_UNICAST, 0, 0, 0, 0}
	payload := appendAttribute(header, unix.RTA_TABLE, binary.NativeEndian.AppendUint32(nil, 52))
	payload = appendAttribute(payload, unix.RTA_DST, []byte{100, 64, 0, 0})
	payload = appendAttribute(payload, unix.RTA_OIF, binary.NativeEndian.AppendUint32(nil, 5))
	got, ok := parsePolicyRoute(payload)
	if !ok || got != (policyRoute{Table: 52, Dst: netip.MustParsePrefix("100.64.0.0/10"), OutIndex: 5}) {
		t.Fatalf("parsePolicyRoute() = %+v, %v", got, ok)
	}

	def := []byte{unix.AF_INET6, 0, 0, 0, 254, 0, 0, unix.RTN_UNICAST, 0, 0, 0, 0}
	def = appendAttribute(def, unix.RTA_OIF, binary.NativeEndian.AppendUint32(nil, 7))
	if got, ok := parsePolicyRoute(def); !ok || got.Dst != netip.MustParsePrefix("::/0") || got.Table != 254 {
		t.Fatalf("default route = %+v, %v", got, ok)
	}
	local := []byte{unix.AF_INET, 32, 0, 0, 255, 0, 0, unix.RTN_LOCAL, 0, 0, 0, 0}
	if _, ok := parsePolicyRoute(appendAttribute(local, unix.RTA_OIF, binary.NativeEndian.AppendUint32(nil, 5))); ok {
		t.Fatal("local route parsed as unicast")
	}
}

func TestParseRuleLookupTableKeepsOnlyLookups(t *testing.T) {
	lookup := []byte{unix.AF_INET, 0, 0, 0, 0, 0, 0, unix.FR_ACT_TO_TBL, 0, 0, 0, 0}
	lookup = appendAttribute(lookup, unix.FRA_TABLE, binary.NativeEndian.AppendUint32(nil, 2022))
	if table, ok := parseRuleLookupTable(lookup); !ok || table != 2022 {
		t.Fatalf("lookup rule = %d, %v", table, ok)
	}
	gotoRule := []byte{unix.AF_INET, 0, 0, 0, 0, 0, 0, unix.FR_ACT_GOTO, 0, 0, 0, 0}
	if _, ok := parseRuleLookupTable(gotoRule); ok {
		t.Fatal("goto rule counted as a table lookup")
	}
}

// The live read must work unprivileged: dumping rules and routes needs no
// capability.
func TestReadHostRoutingOnThisHost(t *testing.T) {
	view, err := readLiveHostRouting()
	if err != nil {
		t.Skipf("no rtnetlink here: %v", err)
	}
	if _, ok := view.RuleTables[254]; !ok && len(view.RuleTables) > 0 {
		t.Fatalf("rule tables %v lack main", view.RuleTables)
	}
}

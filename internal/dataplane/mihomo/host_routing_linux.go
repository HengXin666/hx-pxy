//go:build linux

package mihomo

import (
	"context"
	"encoding/binary"
	"fmt"
	"net/netip"

	"golang.org/x/sys/unix"
)

// rtMessageSize is sizeof(struct rtmsg).
const rtMessageSize = 12

// readHostRouting dumps every ip rule and every route of every table, the
// way `ip rule` and `ip route show table all` do, over rtnetlink.
func readHostRouting(ctx context.Context) (*hostRouting, error) {
	rules, err := netlinkRequest(ctx, unix.RTM_GETRULE, unix.NLM_F_DUMP, make([]byte, fibRuleHeaderSize))
	if err != nil {
		return nil, fmt.Errorf("list ip rules: %w", err)
	}
	routes, err := netlinkRequest(ctx, unix.RTM_GETROUTE, unix.NLM_F_DUMP, make([]byte, rtMessageSize))
	if err != nil {
		return nil, fmt.Errorf("list routes: %w", err)
	}
	view := &hostRouting{RuleTables: make(map[uint32]struct{})}
	for _, payload := range rules {
		if table, ok := parseRuleLookupTable(payload); ok {
			view.RuleTables[table] = struct{}{}
		}
	}
	for _, payload := range routes {
		if route, ok := parsePolicyRoute(payload); ok {
			view.Routes = append(view.Routes, route)
		}
	}
	return view, nil
}

// parseRuleLookupTable returns the table of a rule whose action is a table
// lookup (FR_ACT_TO_TBL); goto, nop and unreachable rules route nothing.
func parseRuleLookupTable(payload []byte) (uint32, bool) {
	if len(payload) < fibRuleHeaderSize || payload[7] != unix.FR_ACT_TO_TBL {
		return 0, false
	}
	table := uint32(payload[4])
	forEachAttribute(payload[fibRuleHeaderSize:], func(kind uint16, value []byte) {
		if kind == unix.FRA_TABLE && len(value) >= 4 {
			table = binary.NativeEndian.Uint32(value)
		}
	})
	return table, table != 0
}

// parsePolicyRoute reads one RTM_NEWROUTE payload: struct rtmsg, then
// RTA_DST, RTA_OIF and RTA_TABLE. Only unicast routes with an outgoing
// interface count; a multipath route (no RTA_OIF) is skipped.
func parsePolicyRoute(payload []byte) (policyRoute, bool) {
	if len(payload) < rtMessageSize || payload[7] != unix.RTN_UNICAST {
		return policyRoute{}, false
	}
	family, bits := payload[0], int(payload[1])
	route := policyRoute{Table: uint32(payload[4])}
	var dst netip.Addr
	forEachAttribute(payload[rtMessageSize:], func(kind uint16, value []byte) {
		switch kind {
		case unix.RTA_DST:
			dst, _ = netip.AddrFromSlice(value)
		case unix.RTA_OIF:
			if len(value) >= 4 {
				route.OutIndex = int(binary.NativeEndian.Uint32(value))
			}
		case unix.RTA_TABLE:
			if len(value) >= 4 {
				route.Table = binary.NativeEndian.Uint32(value)
			}
		}
	})
	if !dst.IsValid() {
		switch family {
		case unix.AF_INET:
			dst = netip.IPv4Unspecified()
		case unix.AF_INET6:
			dst = netip.IPv6Unspecified()
		default:
			return policyRoute{}, false
		}
	}
	prefix, err := dst.Prefix(bits)
	if err != nil || route.OutIndex == 0 {
		return policyRoute{}, false
	}
	route.Dst = prefix
	return route, true
}

// forEachAttribute walks netlink attributes (struct rtattr + value).
func forEachAttribute(rest []byte, visit func(kind uint16, value []byte)) {
	for len(rest) >= unix.SizeofRtAttr {
		length := int(binary.NativeEndian.Uint16(rest[0:2]))
		kind := binary.NativeEndian.Uint16(rest[2:4]) & nlaTypeMask
		if length < unix.SizeofRtAttr || length > len(rest) {
			return
		}
		visit(kind, rest[unix.SizeofRtAttr:length])
		aligned := (length + unix.NLMSG_ALIGNTO - 1) &^ (unix.NLMSG_ALIGNTO - 1)
		if aligned > len(rest) {
			return
		}
		rest = rest[aligned:]
	}
}

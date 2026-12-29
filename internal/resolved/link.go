package resolved

import (
	"context"
	"fmt"
	"net/netip"
	"syscall"
)

const (
	resolvedName  = "org.freedesktop.resolve1"
	resolvedPath  = "/org/freedesktop/resolve1"
	resolvedIface = "org.freedesktop.resolve1.Manager"
)

/*
RouteAllDNS makes resolved send every lookup to dns over the link with
ifindex: the routing-only domain "~.", default-route on, then the servers.
Mihomo's sing-tun runs the same three `resolvectl` commands in this order.
.agents/notes/implemented/bug-fix/2026-12-29-tun-dns-and-switch-latency.md
*/
func RouteAllDNS(ctx context.Context, c *Conn, ifindex int32, dns []netip.Addr) error {
	if len(dns) == 0 {
		return fmt.Errorf("no DNS server for link %d", ifindex)
	}
	calls := []struct {
		member, signature string
		body              []byte
	}{
		{"SetLinkDomains", "ia(sb)", domainsBody(ifindex)},
		{"SetLinkDefaultRoute", "ib", defaultRouteBody(ifindex)},
		{"SetLinkDNS", "ia(iay)", dnsBody(ifindex, dns)},
	}
	for _, call := range calls {
		if err := c.Call(ctx, resolvedName, resolvedPath, resolvedIface, call.member, call.signature, call.body); err != nil {
			return fmt.Errorf("%s: %w", call.member, err)
		}
	}
	return nil
}

func domainsBody(ifindex int32) []byte {
	var e encoder
	e.i32(ifindex)
	e.array(8, func() {
		e.align(8)
		e.string(".")
		e.bool(true) // routing-only: "~."
	})
	return e.buf
}

func defaultRouteBody(ifindex int32) []byte {
	var e encoder
	e.i32(ifindex)
	e.bool(true)
	return e.buf
}

func dnsBody(ifindex int32, dns []netip.Addr) []byte {
	var e encoder
	e.i32(ifindex)
	e.array(8, func() {
		for _, addr := range dns {
			e.align(8)
			family := int32(syscall.AF_INET6)
			if addr.Is4() {
				family = syscall.AF_INET
			}
			e.i32(family)
			raw := addr.AsSlice()
			e.array(1, func() { e.buf = append(e.buf, raw...) })
		}
	})
	return e.buf
}

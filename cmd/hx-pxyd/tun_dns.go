package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"time"

	"github.com/HengXin666/hx-pxy/internal/resolved"
)

/*
`hx-pxyd tun-dns <device>` points systemd-resolved at the DNS address of the
client TUN (the address after the TUN's own, as Mihomo's sing-tun does). The
data plane runs it through `setpriv --no-new-privs` with no capabilities, so
polkit's subject is this program at its stable path, which the desktop's
trust rule for TUN DNS names, instead of /usr/bin/resolvectl (issue #174).
.agents/notes/implemented/bug-fix/2026-12-29-tun-dns-and-switch-latency.md
*/
func runTUNDNS(args []string, stderr io.Writer) error {
	if len(args) != 1 || args[0] == "" {
		return errors.New("usage: hx-pxyd tun-dns <device>")
	}
	device, err := net.InterfaceByName(args[0])
	if err != nil {
		return fmt.Errorf("find %s: %w", args[0], err)
	}
	addrs, err := device.Addrs()
	if err != nil {
		return fmt.Errorf("read %s addresses: %w", args[0], err)
	}
	dns := tunDNSServers(addrs)
	if len(dns) == 0 {
		return fmt.Errorf("%s has no address to derive its DNS from", args[0])
	}
	// The calls may wait on a polkit card the user answers.
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	conn, err := resolved.Dial(ctx, resolved.SystemBusSocket)
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := resolved.RouteAllDNS(ctx, conn, int32(device.Index), dns); err != nil {
		return err
	}
	fmt.Fprintf(stderr, "resolved: %s (index %d) answers all lookups via %v\n", device.Name, device.Index, dns)
	return nil
}

// tunDNSHelper is the command the data plane runs to set the TUN DNS:
// setpriv --no-new-privs drops this binary's file capabilities for the
// child, which keeps it dumpable so polkit's agent can see what it is. Nil
// (Mihomo runs resolvectl as before) when setpriv or this binary's path is
// unknown.
func tunDNSHelper() []string {
	setpriv, err := exec.LookPath("setpriv")
	if err != nil {
		return nil
	}
	self, err := os.Executable()
	if err != nil {
		return nil
	}
	return []string{setpriv, "--no-new-privs", "--", self, "tun-dns"}
}

// tunDNSServers is the next address after the first IPv4 and first IPv6
// prefix on the link, for prefixes with room for it.
func tunDNSServers(addrs []net.Addr) []netip.Addr {
	var out []netip.Addr
	var have4, have6 bool
	for _, addr := range addrs {
		network, ok := addr.(*net.IPNet)
		if !ok {
			continue
		}
		prefix, ok := netipPrefix(network)
		if !ok {
			continue
		}
		next := prefix.Addr().Next()
		if !next.IsValid() || !prefix.Contains(next) {
			continue
		}
		if prefix.Addr().Is4() && !have4 {
			out, have4 = append(out, next), true
		} else if prefix.Addr().Is6() && !have6 && !prefix.Addr().IsLinkLocalUnicast() {
			out, have6 = append(out, next), true
		}
	}
	return out
}

func netipPrefix(network *net.IPNet) (netip.Prefix, bool) {
	addr, ok := netip.AddrFromSlice(network.IP)
	if !ok {
		return netip.Prefix{}, false
	}
	ones, _ := network.Mask.Size()
	return netip.PrefixFrom(addr.Unmap(), ones), true
}

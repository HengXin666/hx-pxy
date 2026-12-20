package mihomo

import (
	"context"
	"errors"
	"io/fs"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// tunRole is what an up TUN device on the host means for hx-pxy.
type tunRole uint8

const (
	// tunOurs is hx-pxy's own client / server TUN (managedTUNDevice).
	tunOurs tunRole = iota + 1
	// tunConflicting takes over the host's default route (another Mihomo
	// client such as Clash Verge's "Meta", an OpenVPN redirect-gateway, a
	// Tailscale exit node): it captures the dials and fights our TUN over
	// the host routes.
	tunConflicting
	// tunCoexisting routes only some networks (a tailnet, an office VPN):
	// it leaves the default route alone and lives next to our TUN; its
	// networks stay off our TUN routes.
	tunCoexisting
)

func (r tunRole) String() string {
	switch r {
	case tunOurs:
		return "ours"
	case tunConflicting:
		return "conflicting"
	case tunCoexisting:
		return "coexisting"
	}
	return "unknown"
}

// hostTUN is one up TUN device and its role; Routes are the networks the
// host routes through a coexisting one.
type hostTUN struct {
	Name   string
	Role   tunRole
	Routes []netip.Prefix
}

// hostTUNs are the up TUN devices of the host, sorted by name.
type hostTUNs []hostTUN

func (h hostTUNs) named(role tunRole) []string {
	names := make([]string, 0)
	for _, device := range h {
		if device.Role == role {
			names = append(names, device.Name)
		}
	}
	return names
}

// conflicting lists the TUNs that take over the default route.
func (h hostTUNs) conflicting() []string { return h.named(tunConflicting) }

// maxCoexistingRoutes bounds the networks added to route-exclude-address.
const maxCoexistingRoutes = 256

// coexistingRoutes are the networks of every coexisting TUN, sorted,
// without a prefix that another one covers, at most maxCoexistingRoutes.
func (h hostTUNs) coexistingRoutes() []netip.Prefix {
	var all []netip.Prefix
	for _, device := range h {
		if device.Role == tunCoexisting {
			all = append(all, device.Routes...)
		}
	}
	routes := outermostPrefixes(all)
	if len(routes) > maxCoexistingRoutes {
		routes = routes[:maxCoexistingRoutes]
	}
	return routes
}

// policyRoute is one unicast route of the host: its table, destination and
// outgoing interface index.
type policyRoute struct {
	Table    uint32
	Dst      netip.Prefix
	OutIndex int
}

// hostRouting is what the TUN classification reads of the policy routing:
// every unicast route of every table, and the tables an ip rule looks up.
type hostRouting struct {
	Routes []policyRoute
	// RuleTables are the tables some `ip rule` sends lookups to; main is
	// always consulted.
	RuleTables map[uint32]struct{}
}

const routeTableMain, routeTableLocal = 254, 255

func (r *hostRouting) consulted(table uint32) bool {
	if table == routeTableMain {
		return true
	}
	_, ok := r.RuleTables[table]
	return ok
}

// takeoverShare is how much of the address space a TUN's routes in one
// consulted table must cover to count as the default route: 0/0, OpenVPN's
// 0/1 + 128/1, or a Mihomo TUN's 0/0 minus its route-exclude-address.
const takeoverShare = 0.5

// takesOverDefault reports whether the host sends at least takeoverShare of
// the IPv4 space, or of the IPv6 global unicast space (2000::/3), through
// the interface in some consulted table.
func (r *hostRouting) takesOverDefault(index int) bool {
	byTable := make(map[uint32][]netip.Prefix)
	for _, route := range r.Routes {
		if route.OutIndex == index && route.Table != routeTableLocal && r.consulted(route.Table) {
			byTable[route.Table] = append(byTable[route.Table], route.Dst)
		}
	}
	for _, prefixes := range byTable {
		var share4, share6 float64
		for _, prefix := range outermostPrefixes(prefixes) {
			if prefix.Addr().Is4() {
				share4 += prefixShare(prefix, netip.PrefixFrom(netip.IPv4Unspecified(), 0))
			} else {
				share6 += prefixShare(prefix, ipv6GlobalUnicast)
			}
		}
		if share4 >= takeoverShare || share6 >= takeoverShare {
			return true
		}
	}
	return false
}

// networks lists the destinations the host routes through the interface in
// a consulted table, leaving out default-sized routes, link-local and
// multicast ones.
func (r *hostRouting) networks(index int) []netip.Prefix {
	var out []netip.Prefix
	for _, route := range r.Routes {
		if route.OutIndex != index || route.Table == routeTableLocal || !r.consulted(route.Table) {
			continue
		}
		addr := route.Dst.Addr()
		if route.Dst.Bits() == 0 || addr.IsLinkLocalUnicast() || addr.IsMulticast() || addr.IsLoopback() {
			continue
		}
		out = append(out, route.Dst.Masked())
	}
	return out
}

var ipv6GlobalUnicast = netip.MustParsePrefix("2000::/3")

// prefixShare is the part of space that prefix covers, 0..1.
func prefixShare(prefix, space netip.Prefix) float64 {
	if !prefix.Overlaps(space) {
		return 0
	}
	if prefix.Bits() <= space.Bits() {
		return 1
	}
	share := 1.0
	for range prefix.Bits() - space.Bits() {
		share /= 2
	}
	return share
}

// outermostPrefixes sorts, masks and dedupes prefixes, dropping every one
// that another covers.
func outermostPrefixes(prefixes []netip.Prefix) []netip.Prefix {
	sorted := make([]netip.Prefix, 0, len(prefixes))
	for _, prefix := range prefixes {
		sorted = append(sorted, prefix.Masked())
	}
	slices.SortFunc(sorted, func(a, b netip.Prefix) int {
		if a.Addr().Is4() != b.Addr().Is4() {
			if a.Addr().Is4() {
				return -1
			}
			return 1
		}
		if c := a.Addr().Compare(b.Addr()); c != 0 {
			return c
		}
		return a.Bits() - b.Bits()
	})
	out := sorted[:0:0]
	for _, prefix := range sorted {
		if len(out) > 0 {
			last := out[len(out)-1]
			if last.Addr().Is4() == prefix.Addr().Is4() && last.Bits() <= prefix.Bits() && last.Contains(prefix.Addr()) {
				continue
			}
		}
		out = append(out, prefix)
	}
	return out
}

// classifyHostTUNs gives every up TUN device its role. The policy routing is
// read only when a TUN other than ours is up; when it cannot be read, every
// such TUN counts as conflicting, since keeping our TUN off is the safe side.
/*
只有接管默认路由的外来 TUN 才算冲突, 其余共存并留在我们的 TUN 路由之外
.agents/notes/implemented/bug-fix/2026-12-20-coexisting-host-tuns.md
*/
func classifyHostTUNs(sysClassNet string, devices []net.Interface, routing func() (*hostRouting, error)) hostTUNs {
	var tuns hostTUNs
	var view *hostRouting
	read := false
	for _, device := range devices {
		if !upTUNDevice(sysClassNet, device) {
			continue
		}
		if device.Name == managedTUNDevice {
			tuns = append(tuns, hostTUN{Name: device.Name, Role: tunOurs})
			continue
		}
		if !read {
			read = true
			if routing != nil {
				if current, err := routing(); err == nil {
					view = current
				}
			}
		}
		switch {
		case view == nil || view.takesOverDefault(device.Index):
			tuns = append(tuns, hostTUN{Name: device.Name, Role: tunConflicting})
		default:
			tuns = append(tuns, hostTUN{Name: device.Name, Role: tunCoexisting, Routes: view.networks(device.Index)})
		}
	}
	slices.SortFunc(tuns, func(a, b hostTUN) int { return strings.Compare(a.Name, b.Name) })
	return tuns
}

// liveHostTUNs classifies the TUN devices up on this host now.
func liveHostTUNs() hostTUNs {
	devices, err := net.Interfaces()
	if err != nil {
		return nil
	}
	return classifyHostTUNs(linuxSysClassNet, devices, readLiveHostRouting)
}

// hostRoutingTimeout bounds one read of the host's rules and routes.
const hostRoutingTimeout = 2 * time.Second

func readLiveHostRouting() (*hostRouting, error) {
	ctx, cancel := context.WithTimeout(context.Background(), hostRoutingTimeout)
	defer cancel()
	return readHostRouting(ctx)
}

// iffTUN is the IFF_TUN bit of tun_flags; TAP devices carry IFF_TAP instead
const iffTUN = 0x0001

// upTUNDevice reports whether the interface is up and a layer 3 TUN device,
// the kind host proxies route host traffic through; TAP devices such as VM
// vnet ports carry guest frames and never capture host dials. The kernel
// exposes tun_flags under sysfs only for TUN and TAP devices; a value that
// cannot be read or parsed counts as TUN, since binding is the safe side
func upTUNDevice(sysClassNet string, device net.Interface) bool {
	if device.Flags&net.FlagUp == 0 {
		return false
	}
	raw, err := os.ReadFile(filepath.Join(sysClassNet, device.Name, "tun_flags"))
	if errors.Is(err, fs.ErrNotExist) {
		return false
	}
	if err != nil {
		return true
	}
	flags, err := strconv.ParseUint(strings.TrimSpace(string(raw)), 0, 32)
	return err != nil || flags&iffTUN != 0
}

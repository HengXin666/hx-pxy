package mihomo

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"net/netip"
	"os"
	"strconv"
	"strings"
)

// Apps with their own HTTPDNS (WeChat's input method asks Tencent's resolver
// over HTTPS) dial addresses Mihomo's DNS never returns, so /dns/query alone
// misses them. The keeper also learns from live connections: a TUN connection
// whose sniffed host is a bypass domain names the app's TUN-side socket
// (sourceIP:sourcePort), and the kernel's socket table gives that socket's
// remote address, which is what the app really dialed even after the sniffer
// cleared destinationIP. That first connection still runs through the TUN;
// the rule added for its address keeps the later ones off it.

// procNetTCPPaths are the kernel socket tables the learner reads.
var procNetTCPPaths = []string{"/proc/net/tcp", "/proc/net/tcp6"}

// bypassLearner returns addresses seen for the given domains outside
// Mihomo's DNS answers; nil or empty when there is nothing to learn.
type bypassLearner func(ctx context.Context, domains []string) map[string][]netip.Addr

// bypassConnection is the part of a Mihomo /connections entry the learner
// reads.
type bypassConnection struct {
	Metadata struct {
		Network       string       `json:"network"`
		Host          string       `json:"host"`
		SniffHost     string       `json:"sniffHost"`
		SourceIP      string       `json:"sourceIP"`
		SourcePort    flexiblePort `json:"sourcePort"`
		DestinationIP string       `json:"destinationIP"`
	} `json:"metadata"`
}

// flexiblePort decodes a port Mihomo writes as a string ("59612") or, in
// other builds, as a number.
type flexiblePort uint16

func (p *flexiblePort) UnmarshalJSON(raw []byte) error {
	text := strings.Trim(string(raw), `"`)
	if text == "" || text == "null" {
		*p = 0
		return nil
	}
	value, err := strconv.ParseUint(text, 10, 16)
	if err != nil {
		return err
	}
	*p = flexiblePort(value)
	return nil
}

// learnBypassConnections reads Mihomo's live connections and the kernel's
// TCP socket tables; any failure just learns nothing this tick.
func (m *Manager) learnBypassConnections(ctx context.Context, domains []string) map[string][]netip.Addr {
	if len(domains) == 0 {
		return nil
	}
	var answer struct {
		Connections []bypassConnection `json:"connections"`
	}
	if _, err := m.controllerCall(ctx, "GET", "/connections", nil, tunBypassQueryTimeout, &answer); err != nil {
		return nil
	}
	var sockets map[netip.AddrPort]netip.AddrPort
	if needsSocketTable(answer.Connections, domains) {
		sockets = readProcNetTCP(procNetTCPPaths)
	}
	return bypassConnectionAddrs(answer.Connections, domains, sockets)
}

// needsSocketTable reports whether any matching connection lacks a usable
// destinationIP, so the socket tables are only read when they can help.
func needsSocketTable(connections []bypassConnection, domains []string) bool {
	for _, connection := range connections {
		if len(matchBypassDomains(connection, domains)) == 0 {
			continue
		}
		if !realDestination(connection.Metadata.DestinationIP).IsValid() {
			return true
		}
	}
	return false
}

// bypassConnectionAddrs maps each bypass domain to the addresses its live
// connections went to: destinationIP when it is a real one, and the remote
// end of the kernel socket whose local end is the connection's source.
func bypassConnectionAddrs(connections []bypassConnection, domains []string, sockets map[netip.AddrPort]netip.AddrPort) map[string][]netip.Addr {
	out := map[string][]netip.Addr{}
	for _, connection := range connections {
		matched := matchBypassDomains(connection, domains)
		if len(matched) == 0 {
			continue
		}
		var addrs []netip.Addr
		if addr := realDestination(connection.Metadata.DestinationIP); addr.IsValid() {
			addrs = append(addrs, addr)
		}
		if network := strings.ToLower(connection.Metadata.Network); network == "" || network == "tcp" {
			if source, err := netip.ParseAddr(connection.Metadata.SourceIP); err == nil && connection.Metadata.SourcePort != 0 {
				local := netip.AddrPortFrom(source.Unmap(), uint16(connection.Metadata.SourcePort))
				if remote, ok := sockets[local]; ok {
					addrs = append(addrs, remote.Addr())
				}
			}
		}
		for _, domain := range matched {
			out[domain] = append(out[domain], addrs...)
		}
	}
	return out
}

// realDestination is destinationIP unless it is empty or a fake-ip address.
func realDestination(value string) netip.Addr {
	addr, err := netip.ParseAddr(value)
	if err != nil {
		return netip.Addr{}
	}
	addr = addr.Unmap()
	if netip.MustParsePrefix("198.18.0.0/15").Contains(addr) {
		return netip.Addr{}
	}
	return addr
}

// matchBypassDomains returns the bypass domains the connection's host or
// sniffed host falls under, with DOMAIN-SUFFIX semantics: the domain itself
// or any name below it.
func matchBypassDomains(connection bypassConnection, domains []string) []string {
	var matched []string
	for _, domain := range domains {
		want := normalizeHost(domain)
		if want == "" {
			continue
		}
		for _, host := range []string{connection.Metadata.Host, connection.Metadata.SniffHost} {
			host = normalizeHost(host)
			if host == want || strings.HasSuffix(host, "."+want) {
				matched = append(matched, domain)
				break
			}
		}
	}
	return matched
}

func normalizeHost(host string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
}

// readProcNetTCP merges the socket tables at paths into local -> remote;
// a missing or unreadable table is skipped.
func readProcNetTCP(paths []string) map[netip.AddrPort]netip.AddrPort {
	out := map[netip.AddrPort]netip.AddrPort{}
	for _, path := range paths {
		file, err := os.Open(path)
		if err != nil {
			continue
		}
		sockets, _ := parseProcNetTCP(file)
		_ = file.Close()
		for local, remote := range sockets {
			out[local] = remote
		}
	}
	return out
}

// parseProcNetTCP reads a /proc/net/tcp or /proc/net/tcp6 table into local
// -> remote for every socket with a remote end; malformed lines are skipped.
func parseProcNetTCP(r io.Reader) (map[netip.AddrPort]netip.AddrPort, error) {
	out := map[netip.AddrPort]netip.AddrPort{}
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 3 || !strings.HasSuffix(fields[0], ":") {
			continue
		}
		local, err := parseProcAddrPort(fields[1])
		if err != nil {
			continue
		}
		remote, err := parseProcAddrPort(fields[2])
		if err != nil || remote.Port() == 0 || remote.Addr().IsUnspecified() {
			continue
		}
		out[local] = remote
	}
	return out, scanner.Err()
}

// parseProcAddrPort decodes "0100A8C0:01BB": the address is 32-bit words in
// host (little-endian) byte order, one for IPv4 and four for IPv6; the port
// is plain hex. IPv4-mapped IPv6 addresses come back unmapped.
func parseProcAddrPort(field string) (netip.AddrPort, error) {
	addrHex, portHex, ok := strings.Cut(field, ":")
	if !ok {
		return netip.AddrPort{}, errors.New("no port")
	}
	raw, err := hex.DecodeString(addrHex)
	if err != nil || (len(raw) != 4 && len(raw) != 16) {
		return netip.AddrPort{}, errors.New("bad address")
	}
	port, err := strconv.ParseUint(portHex, 16, 16)
	if err != nil {
		return netip.AddrPort{}, err
	}
	bytes := make([]byte, len(raw))
	for word := 0; word < len(raw); word += 4 {
		binary.BigEndian.PutUint32(bytes[word:], binary.LittleEndian.Uint32(raw[word:]))
	}
	addr, _ := netip.AddrFromSlice(bytes)
	return netip.AddrPortFrom(addr.Unmap(), uint16(port)), nil
}

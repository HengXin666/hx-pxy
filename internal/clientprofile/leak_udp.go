package clientprofile

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"time"
)

// The proxied UDP probe of the leak check: one STUN Binding Request through
// the hx-diag listener's SOCKS5 UDP ASSOCIATE (RFC 1928 §7), so it takes the
// user's rules the way a program's UDP does under the TUN (WebRTC, QUIC).
// The answer is the address the STUN server saw: the node's exit when the
// node carries UDP, the real address when Mihomo skipped the node and let
// the datagram out DIRECT, nothing when strict mode rejected it.

// ProxyUDP verdicts of LeakExits.ProxyUDPVia.
const (
	UDPViaNode     = "node"     // answered through the node
	UDPViaDirect   = "direct"   // Mihomo sent it DIRECT (answered or not)
	UDPViaRejected = "rejected" // no answer, the data plane rejected it
	UDPViaNone     = "none"     // no answer for another reason
)

// socks5STUN asks server through the SOCKS5 proxy at proxy. whileOpen, when
// set, runs with the local UDP address once the answer is in (or not) and
// before the association closes, so the data plane's table still holds it.
func socks5STUN(ctx context.Context, proxy, server string, whileOpen func(source string)) LeakExit {
	ctx, cancel := context.WithTimeout(ctx, leakProbeTimeout)
	defer cancel()
	control, err := (&net.Dialer{Timeout: time.Second}).DialContext(ctx, "tcp", proxy)
	if err != nil {
		return LeakExit{Error: probeErrorText(err)}
	}
	defer control.Close()
	deadline, _ := ctx.Deadline()
	_ = control.SetDeadline(deadline)
	relay, err := socks5Associate(control)
	if err != nil {
		return LeakExit{Error: err.Error()}
	}
	if relay.IP.IsUnspecified() {
		host, _, _ := net.SplitHostPort(proxy)
		relay.IP = net.ParseIP(host)
	}
	packet, err := net.DialUDP("udp", nil, relay)
	if err != nil {
		return LeakExit{Error: probeErrorText(err)}
	}
	defer packet.Close()
	_ = packet.SetDeadline(deadline)
	host, portText, err := net.SplitHostPort(server)
	if err != nil {
		return LeakExit{Error: err.Error()}
	}
	port, _ := strconv.Atoi(portText)
	request, transaction := stunBindingRequest()
	datagram := append(socks5UDPHeader(host, port), request...)
	answer := make([]byte, 1500)
	if whileOpen != nil {
		// the association is still open: its flow is in the data plane's table
		defer whileOpen(packet.LocalAddr().String())
	}
	for attempt := 0; attempt < 2; attempt++ {
		if _, err := packet.Write(datagram); err != nil {
			return LeakExit{Error: probeErrorText(err)}
		}
		_ = packet.SetReadDeadline(time.Now().Add(1500 * time.Millisecond))
		size, err := packet.Read(answer)
		if err != nil {
			continue
		}
		payload, err := socks5UDPPayload(answer[:size])
		if err != nil {
			continue
		}
		if addr, err := parseSTUNResponse(payload, transaction); err == nil {
			return LeakExit{IP: addr.String(), OK: true}
		}
	}
	return LeakExit{Error: "STUN 经代理无应答 (UDP 被拒或节点不通 UDP)"}
}

// socks5Associate greets without authentication and asks for a UDP
// association; it returns the relay address the proxy answered.
func socks5Associate(control net.Conn) (*net.UDPAddr, error) {
	if _, err := control.Write([]byte{5, 1, 0}); err != nil {
		return nil, err
	}
	greeting := make([]byte, 2)
	if _, err := io.ReadFull(control, greeting); err != nil {
		return nil, fmt.Errorf("SOCKS5 greeting: %w", err)
	}
	if greeting[0] != 5 || greeting[1] != 0 {
		return nil, errors.New("SOCKS5 proxy wants authentication")
	}
	if _, err := control.Write([]byte{5, 3, 0, 1, 0, 0, 0, 0, 0, 0}); err != nil {
		return nil, err
	}
	return readSOCKS5Reply(control)
}

// readSOCKS5Reply reads VER REP RSV ATYP BND.ADDR BND.PORT.
func readSOCKS5Reply(reader io.Reader) (*net.UDPAddr, error) {
	head := make([]byte, 4)
	if _, err := io.ReadFull(reader, head); err != nil {
		return nil, fmt.Errorf("SOCKS5 reply: %w", err)
	}
	if head[0] != 5 {
		return nil, errors.New("not a SOCKS5 reply")
	}
	if head[1] != 0 {
		return nil, fmt.Errorf("SOCKS5 UDP ASSOCIATE refused (code %d; listener without udp)", head[1])
	}
	var size int
	switch head[3] {
	case 1:
		size = 4
	case 4:
		size = 16
	default:
		return nil, errors.New("SOCKS5 reply with an unsupported address type")
	}
	body := make([]byte, size+2)
	if _, err := io.ReadFull(reader, body); err != nil {
		return nil, fmt.Errorf("SOCKS5 reply: %w", err)
	}
	return &net.UDPAddr{IP: net.IP(body[:size]), Port: int(binary.BigEndian.Uint16(body[size:]))}, nil
}

// socks5UDPHeader is RSV RSV FRAG ATYP DST.ADDR DST.PORT for a datagram to
// host:port; a name goes as a domain so the data plane's rules see it.
func socks5UDPHeader(host string, port int) []byte {
	header := []byte{0, 0, 0}
	if ip := net.ParseIP(host); ip != nil {
		if v4 := ip.To4(); v4 != nil {
			header = append(append(header, 1), v4...)
		} else {
			header = append(append(header, 4), ip.To16()...)
		}
	} else {
		header = append(append(header, 3, byte(len(host))), host...)
	}
	return binary.BigEndian.AppendUint16(header, uint16(port))
}

// socks5UDPPayload strips the header of a relayed datagram.
func socks5UDPPayload(datagram []byte) ([]byte, error) {
	if len(datagram) < 4 || datagram[2] != 0 {
		return nil, errors.New("short or fragmented SOCKS5 datagram")
	}
	offset := 4
	switch datagram[3] {
	case 1:
		offset += 4
	case 4:
		offset += 16
	case 3:
		if len(datagram) < 5 {
			return nil, errors.New("short SOCKS5 datagram")
		}
		offset += 1 + int(datagram[4])
	default:
		return nil, errors.New("SOCKS5 datagram with an unsupported address type")
	}
	offset += 2
	if len(datagram) < offset {
		return nil, errors.New("short SOCKS5 datagram")
	}
	return datagram[offset:], nil
}

// leakProxyUDP sends the STUN probe through the hx-diag listener when it is
// open and reads the association's rule and chain from the connection table.
func (s *Service) leakProxyUDP(ctx context.Context, settings Settings) (LeakExit, string, []string) {
	if settings.Ports.Diagnose <= 0 {
		return LeakExit{Skipped: true, Error: "诊断入口还没打开"}, "", nil
	}
	address := net.JoinHostPort("127.0.0.1", strconv.Itoa(settings.Ports.Diagnose))
	stunHost, _, _ := net.SplitHostPort(leakTargets.stun)
	var rule string
	var chains []string
	exit := socks5STUN(ctx, address, leakTargets.stun, func(source string) {
		snapshot, err := s.dataplane.Connections(ctx)
		if err != nil {
			return
		}
		if found, ok := findUDPConnection(snapshot.Items, source, stunHost); ok {
			rule, chains = found.Rule, found.Chains
			if found.RulePayload != "" {
				rule += " " + found.RulePayload
			}
		}
	})
	return exit, rule, chains
}

// findUDPConnection is findDiagnoseConnection for the UDP association: the
// source of a relayed datagram is the relay, so it falls back to the newest
// UDP flow to the host that entered by hx-diag.
func findUDPConnection(items []Connection, source, host string) (Connection, bool) {
	var best Connection
	found := false
	for _, item := range items {
		if item.Network != "" && item.Network != "udp" {
			continue
		}
		if source != "" && item.Source == source {
			return item, true
		}
		if item.Inbound != DiagnoseListener || (item.Host != host && item.Host != "") {
			continue
		}
		if !found || item.Start.After(best.Start) {
			best, found = item, true
		}
	}
	return best, found
}

// udpVia classifies the proxied STUN answer against the TCP exit through the
// same listener and the self baseline.
func udpVia(udp, tcp, self LeakExit, chains []string, strict bool) string {
	// the connection table's chain is what Mihomo did; a STUN that got no answer still went where the chain says
	first := ""
	if len(chains) > 0 {
		first = chains[0]
	}
	switch {
	case first == "REJECT" || first == "REJECT-DROP" || (!udp.OK && strict && first == ""):
		return UDPViaRejected
	case !udp.OK && first == "DIRECT":
		return UDPViaDirect
	case !udp.OK:
		return UDPViaNone
	case len(chains) > 0 && chains[0] == "DIRECT" && !(tcp.OK && tcp.IP == udp.IP && tcp.IP != self.IP):
		return UDPViaDirect
	case self.OK && udp.IP == self.IP && tcp.OK && tcp.IP != self.IP:
		return UDPViaDirect
	}
	return UDPViaNode
}

package clientprofile

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Network probes of the leak check. Each one only reads: it dials out and
// looks at what comes back, never changes a setting or a route.

const (
	leakProbeTimeout = 4 * time.Second
	leakTraceBody    = 4 << 10
	stunMagicCookie  = 0x2112A442
)

// LeakExit is one measured exit: the address a remote service saw, and the
// country Cloudflare put it in. Error is set when the probe failed; Skipped
// when it could not run here.
type LeakExit struct {
	IP       string `json:"ip"`
	Location string `json:"location"`
	OK       bool   `json:"ok"`
	Skipped  bool   `json:"skipped,omitempty"`
	Error    string `json:"error,omitempty"`
}

// parseTrace reads Cloudflare's /cdn-cgi/trace lines (ip=…, loc=…).
func parseTrace(body []byte) (LeakExit, error) {
	exit := LeakExit{}
	scanner := bufio.NewScanner(bytes.NewReader(body))
	for scanner.Scan() {
		key, value, found := strings.Cut(scanner.Text(), "=")
		if !found {
			continue
		}
		switch key {
		case "ip":
			exit.IP = strings.TrimSpace(value)
		case "loc":
			exit.Location = strings.ToUpper(strings.TrimSpace(value))
		}
	}
	if _, err := netip.ParseAddr(exit.IP); err != nil {
		return LeakExit{}, errors.New("trace answer has no ip")
	}
	exit.OK = true
	return exit, nil
}

// traceExit fetches a trace URL. proxy is an HTTP proxy address or empty
// for the daemon's own path; network forces tcp4 or tcp6, empty for either.
// whileOpen, when set, runs with the local address of the dial while the
// response is still open (the connection is still in the data plane's table).
func traceExit(ctx context.Context, target, proxy, network string, whileOpen func(source string)) LeakExit {
	var source string
	dialer := &net.Dialer{Timeout: 2 * time.Second}
	transport := &http.Transport{
		DialContext: func(dialContext context.Context, kind, address string) (net.Conn, error) {
			if network != "" {
				kind = network
			}
			connection, err := dialer.DialContext(dialContext, kind, address)
			if err == nil {
				source = connection.LocalAddr().String()
			}
			return connection, err
		},
		DisableKeepAlives: true,
	}
	if proxy != "" {
		transport.Proxy = http.ProxyURL(&url.URL{Scheme: "http", Host: proxy})
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: leakProbeTimeout}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return LeakExit{Error: err.Error()}
	}
	response, err := client.Do(request)
	if err != nil {
		return LeakExit{Error: probeErrorText(err)}
	}
	defer response.Body.Close()
	if whileOpen != nil {
		whileOpen(source)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, leakTraceBody))
	if err != nil {
		return LeakExit{Error: probeErrorText(err)}
	}
	exit, err := parseTrace(body)
	if err != nil {
		return LeakExit{Error: err.Error()}
	}
	return exit
}

// stunBindingRequest is an RFC 5389 Binding Request with a random
// transaction ID.
func stunBindingRequest() ([]byte, []byte) {
	message := make([]byte, 20)
	binary.BigEndian.PutUint16(message[0:], 0x0001)
	binary.BigEndian.PutUint32(message[4:], stunMagicCookie)
	_, _ = rand.Read(message[8:20])
	return message, message[8:20]
}

// parseSTUNResponse returns the mapped address of a Binding Success
// Response: XOR-MAPPED-ADDRESS, else MAPPED-ADDRESS.
func parseSTUNResponse(message, transaction []byte) (netip.Addr, error) {
	if len(message) < 20 || binary.BigEndian.Uint16(message[0:]) != 0x0101 ||
		binary.BigEndian.Uint32(message[4:]) != stunMagicCookie || !bytes.Equal(message[8:20], transaction) {
		return netip.Addr{}, errors.New("not a STUN binding success for this request")
	}
	length := int(binary.BigEndian.Uint16(message[2:]))
	body := message[20:min(len(message), 20+length)]
	var mapped netip.Addr
	for len(body) >= 4 {
		kind, size := binary.BigEndian.Uint16(body[0:]), int(binary.BigEndian.Uint16(body[2:]))
		if len(body) < 4+size {
			break
		}
		value := body[4 : 4+size]
		switch kind {
		case 0x0020:
			if addr, ok := stunAddress(value, true, transaction); ok {
				return addr, nil
			}
		case 0x0001:
			if addr, ok := stunAddress(value, false, transaction); ok {
				mapped = addr
			}
		}
		body = body[4+(size+3)/4*4:]
	}
	if mapped.IsValid() {
		return mapped, nil
	}
	return netip.Addr{}, errors.New("STUN answer has no mapped address")
}

func stunAddress(value []byte, xor bool, transaction []byte) (netip.Addr, bool) {
	if len(value) < 8 {
		return netip.Addr{}, false
	}
	raw := append([]byte{}, value[4:]...)
	if xor {
		key := binary.BigEndian.AppendUint32(nil, stunMagicCookie)
		key = append(key, transaction...)
		for index := range raw {
			raw[index] ^= key[index%len(key)]
		}
	}
	switch {
	case value[1] == 0x01 && len(raw) == 4, value[1] == 0x02 && len(raw) == 16:
		addr, ok := netip.AddrFromSlice(raw)
		return addr.Unmap(), ok
	}
	return netip.Addr{}, false
}

// stunExit sends one Binding Request from the daemon's own UDP socket, the
// path an ordinary program's UDP (QUIC, WebRTC) takes on this host.
func stunExit(ctx context.Context, server string) LeakExit {
	ctx, cancel := context.WithTimeout(ctx, leakProbeTimeout)
	defer cancel()
	connection, err := (&net.Dialer{}).DialContext(ctx, "udp4", server)
	if err != nil {
		return LeakExit{Error: probeErrorText(err)}
	}
	defer connection.Close()
	deadline, _ := ctx.Deadline()
	_ = connection.SetDeadline(deadline)
	request, transaction := stunBindingRequest()
	answer := make([]byte, 1500)
	for attempt := 0; attempt < 2; attempt++ {
		if _, err := connection.Write(request); err != nil {
			return LeakExit{Error: probeErrorText(err)}
		}
		_ = connection.SetReadDeadline(time.Now().Add(1500 * time.Millisecond))
		size, err := connection.Read(answer)
		if err != nil {
			continue
		}
		if addr, err := parseSTUNResponse(answer[:size], transaction); err == nil {
			return LeakExit{IP: addr.String(), OK: true}
		}
	}
	return LeakExit{Error: "STUN 无应答 (UDP 被拒或丢弃)"}
}

// LeakRoute is where the kernel sends a packet to a public address: the
// local address and the interface that owns it. No packet is sent: a UDP
// connect only asks the routing table.
type LeakRoute struct {
	Target    string `json:"target"`
	Source    string `json:"source"`
	Interface string `json:"interface"`
	Error     string `json:"error,omitempty"`
}

func routeProbe(network, target string) LeakRoute {
	route := LeakRoute{Target: target}
	connection, err := net.Dial(network, target)
	if err != nil {
		route.Error = probeErrorText(err)
		return route
	}
	defer connection.Close()
	local, _ := connection.LocalAddr().(*net.UDPAddr)
	if local == nil {
		route.Error = "no local address"
		return route
	}
	route.Source = local.IP.String()
	route.Interface = interfaceOf(local.IP)
	return route
}

func interfaceOf(ip net.IP) string {
	interfaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	for _, candidate := range interfaces {
		addresses, err := candidate.Addrs()
		if err != nil {
			continue
		}
		for _, address := range addresses {
			if prefix, ok := address.(*net.IPNet); ok && prefix.IP.Equal(ip) {
				return candidate.Name
			}
		}
	}
	return ""
}

// tunLike reports an interface name of a TUN: hx-pxy's own, Clash Verge's
// Meta / Mihomo, or a generic tun device.
func tunLike(name string) bool {
	lower := strings.ToLower(name)
	return lower != "" && (strings.Contains(lower, "tun") || lower == "meta" || lower == "mihomo" || strings.HasPrefix(lower, "utun"))
}

// LeakLocale is the daemon's time zone and language, and the country the
// time zone belongs to (zone1970.tab), for comparing with the exit country.
type LeakLocale struct {
	TimeZone string `json:"timeZone"`
	Country  string `json:"country"`
	Language string `json:"language"`
}

func localeProbe() LeakLocale {
	locale := LeakLocale{TimeZone: localTimeZone(), Language: firstNonEmpty(os.Getenv("LC_ALL"), os.Getenv("LANG"))}
	if content, err := os.ReadFile("/usr/share/zoneinfo/zone1970.tab"); err == nil {
		locale.Country = zoneCountry(content, locale.TimeZone)
	}
	return locale
}

func localTimeZone() string {
	if zone := strings.TrimPrefix(os.Getenv("TZ"), ":"); zone != "" {
		return zone
	}
	if target, err := filepath.EvalSymlinks("/etc/localtime"); err == nil {
		if _, zone, found := strings.Cut(target, "zoneinfo/"); found {
			return zone
		}
	}
	return time.Local.String()
}

// zoneCountry finds the zone in zone1970.tab and returns its first country
// code (a zone shared by several countries lists them comma separated).
func zoneCountry(table []byte, zone string) string {
	for _, line := range strings.Split(string(table), "\n") {
		if strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Split(line, "\t")
		if len(fields) >= 3 && fields[2] == zone {
			code, _, _ := strings.Cut(fields[0], ",")
			return code
		}
	}
	return ""
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func describeExit(exit LeakExit) string {
	switch {
	case exit.Skipped:
		return "未测: " + exit.Error
	case !exit.OK:
		return "失败: " + exit.Error
	case exit.Location != "":
		return fmt.Sprintf("%s (%s)", exit.IP, exit.Location)
	}
	return exit.IP
}

package clientprofile

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/HengXin666/hx-pxy/internal/ipaudit"
)

// The automatic audit's slots: IPAuditSlots hidden select groups, each
// holding every proxy, and one loopback mixed listener per group that sends
// its traffic straight there (the data plane compiler adds both while
// Settings.Ports.Audit is set). Each slot audits one node at a time, so
// nodes are traced and audited IPAuditSlots at a time, beside the probe the
// latency and speed tests use

// IPAuditSlots bounds how many nodes the automatic audit uses at once
const IPAuditSlots = 4

// AuditGroupPrefix names the slot groups and listeners; hx-pxy owns it
const AuditGroupPrefix = "hx-audit-"

// AuditGroup is slot index's group and listener name
func AuditGroup(index int) string { return AuditGroupPrefix + strconv.Itoa(index+1) }

// HiddenGroup reports whether name is one of hx-pxy's own hidden groups,
// which are no choice for the user
func HiddenGroup(name string) bool {
	return name == ProbeGroup || name == FetchGroup || strings.HasPrefix(name, AuditGroupPrefix)
}

// ensureAuditSlots allocates the slot ports the first time and waits until
// their listeners accept
func (s *Service) ensureAuditSlots(ctx context.Context) ([]int, error) {
	settings, err := s.Settings(ctx)
	if err != nil {
		return nil, err
	}
	ports := settings.Ports.Audit
	if !ports.On() {
		chosen, err := freeLoopbackPorts(IPAuditSlots)
		if err != nil {
			return nil, err
		}
		copy(ports[:], chosen)
		if err := s.updateSettings(ctx, nil, func(next *Settings) error {
			next.Ports.Audit = ports
			return nil
		}); err != nil {
			return nil, fmt.Errorf("enable the audit listeners: %w", err)
		}
	}
	for _, port := range ports {
		if err := waitLoopback(ctx, net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), "the audit listener"); err != nil {
			return nil, err
		}
	}
	return ports[:], nil
}

// releaseAuditSlots removes the slot listeners once the audit is off
func (s *Service) releaseAuditSlots(ctx context.Context) error {
	settings, err := s.Settings(ctx)
	if err != nil || !settings.Ports.Audit.On() {
		return err
	}
	return s.updateSettings(ctx, nil, func(next *Settings) error {
		next.Ports.Audit = AuditPorts{}
		return nil
	})
}

func freeLoopbackPorts(count int) ([]int, error) {
	listeners := make([]net.Listener, 0, count)
	defer func() {
		for _, listener := range listeners {
			_ = listener.Close()
		}
	}()
	ports := make([]int, 0, count)
	for range count {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return nil, fmt.Errorf("find a free loopback port: %w", err)
		}
		listeners = append(listeners, listener)
		ports = append(ports, listener.Addr().(*net.TCPAddr).Port)
	}
	return ports, nil
}

// slotFetcher selects node on slot index and reads through its listener; a
// fresh transport per node, so no kept-alive tunnel leaks to the next one
func (s *Service) slotFetcher(ctx context.Context, index, port int, node string) (ipaudit.Fetcher, func(), error) {
	if err := s.dataplane.SelectProxy(ctx, AuditGroup(index), node); err != nil {
		return nil, nil, fmt.Errorf("%w: cannot audit %q: %v", ErrInvalid, node, err)
	}
	transport := &http.Transport{
		Proxy:               http.ProxyURL(&url.URL{Scheme: "http", Host: net.JoinHostPort("127.0.0.1", strconv.Itoa(port))}),
		MaxIdleConnsPerHost: 2,
		IdleConnTimeout:     10 * time.Second,
		TLSHandshakeTimeout: 10 * time.Second,
		DisableCompression:  true,
	}
	return ipaudit.NewHTTPFetcher(transport), transport.CloseIdleConnections, nil
}

package clientprofile

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// The probe: one loopback mixed listener whose traffic goes straight to a
// hidden select group holding every proxy (ProbeGroup), so the control plane
// can send a test request through any one node without touching the user's
// groups or rules. Real latency and the speed test select the node on that
// group and dial the listener. Only one probe runs at a time.

// ProbeGroup is the hidden group the probe listener routes to; the data
// plane compiler adds it, and the listener of the same name, while
// Settings.Ports.Probe is set.
const ProbeGroup = "hx-probe"

// ErrProbeBusy is a second test while one is running.
var ErrProbeBusy = errors.New("probe_busy")

// probeReadyTimeout bounds the wait for the listener after the first apply.
const probeReadyTimeout = 4 * time.Second

// acquireProbe takes the probe for one test; release it when done.
/*
客户端的真延迟, 优选, 网速测试走一个隐藏的测试入口; 规则表由后端折叠
.agents/notes/implemented/feature/2026-12-19-client-tests-and-rule-groups.md
*/
func (s *Service) acquireProbe() (func(), error) {
	if !s.probeMu.TryLock() {
		return nil, ErrProbeBusy
	}
	return s.probeMu.Unlock, nil
}

// probeAddress returns the listener address, allocating a free loopback
// port and applying it the first time.
func (s *Service) probeAddress(ctx context.Context) (string, error) {
	settings, err := s.Settings(ctx)
	if err != nil {
		return "", err
	}
	port := settings.Ports.Probe
	if port == 0 {
		if port, err = freeLoopbackPort(); err != nil {
			return "", err
		}
		chosen := port
		if err := s.updateSettings(ctx, nil, func(next *Settings) error {
			next.Ports.Probe = chosen
			return nil
		}); err != nil {
			return "", fmt.Errorf("enable the test listener: %w", err)
		}
	}
	address := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	if err := waitLoopback(ctx, address, "the test listener"); err != nil {
		return "", err
	}
	return address, nil
}

// waitLoopback waits until a listener the last apply added accepts.
func waitLoopback(ctx context.Context, address, what string) error {
	deadline := time.Now().Add(probeReadyTimeout)
	for {
		connection, err := (&net.Dialer{Timeout: 500 * time.Millisecond}).DialContext(ctx, "tcp", address)
		if err == nil {
			_ = connection.Close()
			return nil
		}
		if time.Now().After(deadline) || ctx.Err() != nil {
			return fmt.Errorf("%w: %s %s does not answer", ErrDataplaneNotReady, what, address)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
}

func freeLoopbackPort() (int, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, fmt.Errorf("find a free loopback port: %w", err)
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port, nil
}

// resolveLeaf follows a group's current member down to a proxy.
func (s *Service) resolveLeaf(ctx context.Context, name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", fmt.Errorf("%w: proxy is required", ErrInvalid)
	}
	groups, err := s.dataplane.ClientGroups(ctx)
	if err != nil {
		return "", err
	}
	byName := make(map[string]Group, len(groups))
	for _, group := range groups {
		byName[group.Name] = group
	}
	for depth := 0; depth < 16; depth++ {
		group, isGroup := byName[name]
		if !isGroup {
			return name, nil
		}
		if group.Now == "" {
			return "", fmt.Errorf("%w: group %q has no current member", ErrInvalid, name)
		}
		name = group.Now
	}
	return "", fmt.Errorf("%w: group nesting is too deep", ErrInvalid)
}

// probeClient selects node on the probe group and returns an HTTP client
// that goes through it. Keep-alive is on so a second request can reuse the
// tunnel.
func (s *Service) probeClient(ctx context.Context, node string, timeout time.Duration) (*http.Client, func(), error) {
	address, err := s.probeAddress(ctx)
	if err != nil {
		return nil, nil, err
	}
	if err := s.dataplane.SelectProxy(ctx, ProbeGroup, node); err != nil {
		return nil, nil, fmt.Errorf("%w: cannot test %q: %v", ErrInvalid, node, err)
	}
	proxyURL := &url.URL{Scheme: "http", Host: address}
	transport := &http.Transport{
		Proxy:               http.ProxyURL(proxyURL),
		MaxIdleConns:        1,
		MaxIdleConnsPerHost: 1,
		IdleConnTimeout:     10 * time.Second,
		TLSHandshakeTimeout: timeout,
		DisableCompression:  true,
	}
	client := &http.Client{Transport: transport, Timeout: timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return client, transport.CloseIdleConnections, nil
}

// RealDelayResult is POST /proxies/{name}/real-delay: Cold is the first
// request (proxy handshake, TLS, request), Delay the second request on the
// warm tunnel, which is the round trip the user feels once connected. 0 is a
// failure or timeout.
type RealDelayResult struct {
	Node  string `json:"node"`
	Delay int    `json:"delay"`
	Cold  int    `json:"cold"`
	Error string `json:"error,omitempty"`
}

// RealDelay measures one proxy (a group means its current proxy).
func (s *Service) RealDelay(ctx context.Context, name string, request DelayRequest) (RealDelayResult, error) {
	if err := s.requireDataplane(); err != nil {
		return RealDelayResult{}, err
	}
	defer s.userTest()()
	target, timeout, err := request.normalize()
	if err != nil {
		return RealDelayResult{}, err
	}
	release, err := s.acquireProbe()
	if err != nil {
		return RealDelayResult{}, err
	}
	defer release()
	node, err := s.resolveLeaf(ctx, name)
	if err != nil {
		return RealDelayResult{}, err
	}
	client, closeIdle, err := s.probeClient(ctx, node, timeout)
	if err != nil {
		return RealDelayResult{}, err
	}
	defer closeIdle()
	result := RealDelayResult{Node: node}
	cold, err := timedGet(ctx, client, target)
	if err != nil {
		result.Error = probeErrorText(err)
		return result, nil
	}
	warm, err := timedGet(ctx, client, target)
	if err != nil {
		warm = cold
	}
	result.Cold, result.Delay = millis(cold), millis(warm)
	return result, nil
}

func timedGet(ctx context.Context, client *http.Client, target string) (time.Duration, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return 0, err
	}
	started := time.Now()
	response, err := client.Do(request)
	if err != nil {
		return 0, err
	}
	elapsed := time.Since(started)
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 64<<10))
	_ = response.Body.Close()
	if response.StatusCode >= 500 {
		return 0, fmt.Errorf("HTTP %d", response.StatusCode)
	}
	return elapsed, nil
}

func millis(d time.Duration) int {
	if d <= 0 {
		return 0
	}
	if ms := int(d.Milliseconds()); ms > 0 {
		return ms
	}
	return 1
}

// probeErrorText is a short, URL-free reason for the UI.
func probeErrorText(err error) string {
	var netErr net.Error
	switch {
	case errors.As(err, &netErr) && netErr.Timeout():
		return "timeout"
	case errors.Is(err, context.Canceled):
		return "canceled"
	}
	text := err.Error()
	if index := strings.LastIndex(text, ": "); index >= 0 {
		text = text[index+2:]
	}
	if len(text) > 120 {
		text = text[:120]
	}
	return text
}

// BestResult is POST /groups/{name}/best: every member's delay and the one
// now selected (empty when nothing answered).
type BestResult struct {
	Group  string         `json:"group"`
	Now    string         `json:"now"`
	Delay  int            `json:"delay"`
	Delays map[string]int `json:"delays"`
}

// BestOfGroup (优选) tests a select group and selects its fastest member.
// Groups that pick by themselves (url-test, fallback, load-balance) are
// invalid: selecting in them has no lasting effect.
func (s *Service) BestOfGroup(ctx context.Context, group string, request DelayRequest, expected *uint64) (BestResult, error) {
	if err := s.requireDataplane(); err != nil {
		return BestResult{}, err
	}
	groups, err := s.dataplane.ClientGroups(ctx)
	if err != nil {
		return BestResult{}, err
	}
	var found *Group
	for index := range groups {
		if groups[index].Name == group {
			found = &groups[index]
		}
	}
	if found == nil {
		return BestResult{}, ErrNotFound
	}
	if found.Type != "select" {
		return BestResult{}, fmt.Errorf("%w: %s groups choose their member by themselves", ErrInvalid, found.Type)
	}
	delays, err := s.GroupDelay(ctx, group, request)
	if err != nil {
		return BestResult{}, err
	}
	result := BestResult{Group: group, Delays: delays}
	best, bestDelay := "", 0
	for _, member := range found.All { // member order breaks ties, so the answer is stable
		delay := delays[member.Name]
		if delay > 0 && (bestDelay == 0 || delay < bestDelay) {
			best, bestDelay = member.Name, delay
		}
	}
	if best == "" {
		return result, nil
	}
	if best != found.Now {
		if _, err := s.SelectGroup(ctx, group, best, expected); err != nil {
			return BestResult{}, err
		}
	}
	result.Now, result.Delay = best, bestDelay
	return result, nil
}

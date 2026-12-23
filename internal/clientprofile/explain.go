package clientprofile

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// The route explanation (GET /explain, MCP explain_route; CLIENT_API §3.8):
// which rule, group chain and exit node a host takes right now, and whether
// that node answers. The diagnosis (diagnose.go) measures one request stage
// by stage; this answers "where does it go" without sending a request to the
// site. The matching, walking and verdict are pure (explain_route.go).

const (
	explainTimeout      = 12 * time.Second
	explainProbeBudget  = 3 * time.Second
	explainProbePoll    = 150 * time.Millisecond
	explainDelayTimeout = 5 * time.Second
	explainDNSTimeout   = 3 * time.Second
	explainDNSShown     = 4
)

// ExplainRequest is the host (or a URL, whose host and port are used) to
// explain. NoProbe skips the CONNECT through the diagnosis listener.
type ExplainRequest struct {
	Host    string `json:"host"`
	NoProbe bool   `json:"noProbe"`
}

// ExplainRoute explains the route of one host. It changes nothing: no
// selection, no setting, no config apply. The probe runs only when the
// diagnosis listener already exists (a diagnosis allocated it), and not
// while a diagnosis runs.
/*
Agent 接入: 站点走哪条规则哪个出口, MCP 工具与发现入口
.agents/notes/implemented/feature/2026-12-22-agent-access-mcp.md
*/
func (s *Service) ExplainRoute(ctx context.Context, request ExplainRequest) (RouteExplanation, error) {
	if err := s.requireDataplane(); err != nil {
		return RouteExplanation{}, err
	}
	host, port, err := explainTarget(request.Host)
	if err != nil {
		return RouteExplanation{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, explainTimeout)
	defer cancel()
	settings, err := s.Settings(ctx)
	if err != nil {
		return RouteExplanation{}, err
	}
	groupList, err := s.dataplane.ClientGroups(ctx)
	if err != nil {
		return RouteExplanation{}, err
	}
	groups := make(map[string]Group, len(groupList))
	for _, group := range groupList {
		groups[group.Name] = group
	}
	result := RouteExplanation{Host: host, Port: port, Mode: settings.Mode, Chain: []RouteHop{}, Notes: []string{}}
	result.DNS = s.explainDNS(ctx, host)

	switch settings.Mode {
	case ModeDirect:
		result.Basis, result.Exit = RouteBasisMode, "DIRECT"
	default:
		rules, rulesErr := s.dataplane.ClientRules(ctx)
		if rulesErr != nil {
			return RouteExplanation{}, rulesErr
		}
		observed, basis, note := s.observeRoute(ctx, host, port, settings.Ports.Diagnose, request.NoProbe)
		if note != "" {
			result.Notes = append(result.Notes, note)
		}
		switch {
		case len(observed.Chains) > 0:
			result.Basis = basis
			result.Chain, result.Exit = chainFromObserved(groups, observed.Chains)
			if settings.Mode != ModeGlobal {
				result.Rule = findRule(rules, observed.Rule, observed.RulePayload, observed.Chains[len(observed.Chains)-1])
			}
			if _, selected := walkChain(groups, firstHop(result.Chain, result.Exit)); selected != "" && selected != result.Exit {
				result.Notes = append(result.Notes, "组当前的选择指向 "+selected+", 与这条连接实际用的出口不同 (连接建立后切换过, 或 url-test 组刚换了节点)")
			}
		case settings.Mode == ModeGlobal:
			result.Basis = RouteBasisMode
			result.Chain, result.Exit = walkChain(groups, "GLOBAL")
		default:
			result.Basis = RouteBasisStatic
			rule, undecided := staticMatch(rules, host, port)
			result.Rule, result.UndecidedRules = rule, undecided
			result.Uncertain = undecided > 0
			if rule != nil {
				result.Chain, result.Exit = walkChain(groups, rule.Proxy)
			}
		}
	}
	result.Node = s.explainNode(ctx, groups, result.Chain, result.Exit)
	result.Verdict, result.Summary = routeVerdict(result)
	return result, nil
}

// firstHop is where the observed chain starts: its first group, else the exit.
func firstHop(chain []RouteHop, exit string) string {
	if len(chain) > 0 {
		return chain[0].Name
	}
	return exit
}

// explainTarget accepts a host, host:port or an http(s) URL.
func explainTarget(raw string) (string, int, error) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return "", 0, fmt.Errorf("%w: host is required", ErrInvalid)
	}
	if len(text) > 2048 {
		return "", 0, fmt.Errorf("%w: host is too long", ErrInvalid)
	}
	if !strings.Contains(text, "://") {
		text = "https://" + text
	}
	parsed, err := url.Parse(text)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" {
		return "", 0, fmt.Errorf("%w: host must be a domain, an IP or an http(s) URL", ErrInvalid)
	}
	host := strings.ToLower(strings.TrimSuffix(parsed.Hostname(), "."))
	port := 443
	if parsed.Scheme == "http" {
		port = 80
	}
	if raw := parsed.Port(); raw != "" {
		if port, err = strconv.Atoi(raw); err != nil || port <= 0 || port > 65535 {
			return "", 0, fmt.Errorf("%w: bad port", ErrInvalid)
		}
	}
	return host, port, nil
}

func (s *Service) explainDNS(ctx context.Context, host string) RouteDNS {
	dns := RouteDNS{Answers: []string{}}
	if _, err := netip.ParseAddr(host); err == nil {
		dns.Skipped = true
		return dns
	}
	callContext, cancel := context.WithTimeout(ctx, explainDNSTimeout)
	defer cancel()
	answers, err := s.dataplane.DNSQuery(callContext, host)
	if err != nil {
		dns.Error = probeErrorText(err)
		return dns
	}
	dns.FakeIP = anyFakeIP(answers)
	if len(answers) > explainDNSShown {
		answers = answers[:explainDNSShown]
	}
	dns.Answers = append(dns.Answers, answers...)
	return dns
}

// observeRoute finds the data plane's own match for the host: a live
// connection to it, else a CONNECT probe through the diagnosis listener.
func (s *Service) observeRoute(ctx context.Context, host string, port, diagnosePort int, noProbe bool) (ConnectionLogEntry, string, string) {
	if snapshot, err := s.dataplane.Connections(ctx); err == nil {
		if found, ok := newestToHost(snapshot.Items, host); ok {
			return ConnectionLogEntry{Rule: found.Rule, RulePayload: found.RulePayload, Chains: found.Chains}, RouteBasisConnection, ""
		}
	}
	switch {
	case noProbe:
		return ConnectionLogEntry{}, "", "没有到这个主机的连接, 按要求没有探测"
	case diagnosePort == 0:
		return ConnectionLogEntry{}, "", "没有到这个主机的连接; 诊断入口还没开启 (先跑一次 diagnose), 没有探测"
	}
	if !s.diagMu.TryLock() {
		return ConnectionLogEntry{}, "", "没有到这个主机的连接; 诊断正在运行, 没有探测"
	}
	defer s.diagMu.Unlock()
	entry, err := s.probeRoute(ctx, net.JoinHostPort("127.0.0.1", strconv.Itoa(diagnosePort)), host, port)
	if err != nil {
		return ConnectionLogEntry{}, "", "探测没有拿到数据面的匹配结果: " + probeErrorText(err)
	}
	note := ""
	if entry.Error != "" {
		note = "探测时数据面拨号 " + firstOf(entry.Chains) + " 失败: " + shortDialError(entry.Error)
	}
	return entry, RouteBasisProbe, note
}

func firstOf(items []string) string {
	if len(items) == 0 {
		return ""
	}
	return items[0]
}

// newestToHost is the newest live connection whose host (or destination IP)
// is the host.
func newestToHost(items []Connection, host string) (Connection, bool) {
	var best Connection
	found := false
	for _, item := range items {
		if len(item.Chains) == 0 || item.Inbound == ProbeGroup || item.Inbound == FetchGroup {
			continue
		}
		matches := strings.EqualFold(strings.TrimSuffix(item.Host, "."), host)
		if !matches {
			if destination, err := netip.ParseAddrPort(item.Destination); err == nil {
				matches = destination.Addr().Unmap().String() == host
			}
		}
		if matches && (!found || item.Start.After(best.Start)) {
			best, found = item, true
		}
	}
	return best, found
}

// probeRoute opens CONNECT host:port through the diagnosis listener (which
// goes through the user's rules), waits until the data plane's table or log
// shows the match, and closes. Nothing is sent to the site.
func (s *Service) probeRoute(ctx context.Context, listener, host string, port int) (ConnectionLogEntry, error) {
	ctx, cancel := context.WithTimeout(ctx, explainProbeBudget)
	defer cancel()
	connectionLog := s.startConnectionLog(ctx)
	connection, err := (&net.Dialer{Timeout: time.Second}).DialContext(ctx, "tcp", listener)
	if err != nil {
		connectionLog.stop(ctx, 0)
		return ConnectionLogEntry{}, err
	}
	defer connection.Close()
	if deadline, ok := ctx.Deadline(); ok {
		_ = connection.SetDeadline(deadline)
	}
	source := connection.LocalAddr().String()
	target := net.JoinHostPort(host, strconv.Itoa(port))
	if _, err := fmt.Fprintf(connection, "CONNECT %s HTTP/1.1\r\nHost: %s\r\nUser-Agent: hx-pxy-explain\r\n\r\n", target, target); err != nil {
		connectionLog.stop(ctx, 0)
		return ConnectionLogEntry{}, err
	}
	// Mihomo answers CONNECT before it dials; the reply is read so the
	// tunnel is surely being set up, its status does not matter.
	if response, err := http.ReadResponse(bufio.NewReader(connection), nil); err == nil {
		_ = response.Body.Close()
	}
	for {
		if snapshot, err := s.dataplane.Connections(ctx); err == nil {
			for _, item := range snapshot.Items {
				if sameSource(item.Source, source) && len(item.Chains) > 0 {
					connectionLog.stop(ctx, 0)
					return ConnectionLogEntry{Source: source, Rule: item.Rule, RulePayload: item.RulePayload, Chains: item.Chains}, nil
				}
			}
		}
		select {
		case <-ctx.Done():
			// The table never showed it (a failed dial never enters it);
			// the log has the match or the dial error.
			if entry, found := pickConnectionLog(connectionLog.stop(context.Background(), diagnoseLogGrace), source); found {
				return entry, nil
			}
			return ConnectionLogEntry{}, ctx.Err()
		case <-time.After(explainProbePoll):
		}
	}
}

// explainNode tests the exit node afresh; nil for DIRECT, REJECT or none.
func (s *Service) explainNode(ctx context.Context, groups map[string]Group, hops []RouteHop, exit string) *RouteNode {
	if exit == "" || isBuiltinExit(exit) {
		return nil
	}
	node := &RouteNode{Name: exit, Tested: true}
	if member, found := cachedMember(groups, hops, exit); found {
		node.Type, node.CachedDelayMs = member.Type, member.Delay
	}
	delay, err := s.dataplane.ProxyDelay(ctx, exit, defaultDelayURL, explainDelayTimeout)
	switch {
	case err != nil:
		node.Error = probeErrorText(err)
	case delay > 0:
		node.Alive, node.DelayMs = true, delay
	default:
		node.Error = "超时"
	}
	return node
}

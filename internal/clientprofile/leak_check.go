package clientprofile

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The leak check (POST /leak-check, CLIENT_API §3.11): the static audit
// (leak_audit.go) plus live probes (leak_probe.go), folded into findings
// and the path app → TUN → rule → group → node → exit. It only reads: no
// setting, listener or route changes, so it also runs while another
// client (Clash Verge) owns the TUN, and then reports that client's path.

// ErrLeakCheckBusy is a second leak check while one is running.
var ErrLeakCheckBusy = errors.New("leak_check_busy")

// Live finding IDs.
const (
	LeakRouteV4      = "route_v4"
	LeakRouteV6      = "route_v6"
	LeakUDPExit      = "udp_exit"
	LeakProxyExit    = "proxy_exit"
	LeakDNSResolver  = "dns_resolver"
	LeakTimeZone     = "timezone"
	LeakProcessesUDP = "process_udp_direct"
)

// TUN owners of LeakCheckResult.TUNOwner.
const (
	LeakOwnerHX      = "hx-pxy"
	LeakOwnerForeign = "foreign"
	LeakOwnerNone    = "none"
)

const (
	leakCheckTimeout = 12 * time.Second
	leakDNSEchoHost  = "whoami.akamai.net"
	leakProcessLimit = 12
)

// leakTargets are what the probes reach; tests point them at loopback.
var leakTargets = struct {
	proxy, self, ipv6, stun, routeV4, routeV6 string
}{
	proxy:   "https://claude.ai/cdn-cgi/trace",
	self:    "https://www.cloudflare.com/cdn-cgi/trace",
	ipv6:    "https://[2606:4700:4700::1111]/cdn-cgi/trace",
	stun:    "stun.cloudflare.com:3478",
	routeV4: "1.1.1.1:53",
	routeV6: "[2606:4700:4700::1111]:53",
}

// LeakHop is one hop of the drawn path; Severity is the worst finding on it.
type LeakHop struct {
	Hop      string `json:"hop"`
	Label    string `json:"label"`
	Severity string `json:"severity"`
}

// LeakExits are the measured exits. Self is the daemon's own path (DIRECT by
// rule under hx-pxy's TUN, so the real address; another client's path while
// it owns the TUN); Proxy goes through the hx-diag listener and the user's
// rules, and only runs when a diagnosis already opened that listener.
type LeakExits struct {
	Self     LeakExit `json:"self"`
	SelfIPv6 LeakExit `json:"selfIpv6"`
	SelfUDP  LeakExit `json:"selfUdp"`
	Proxy    LeakExit `json:"proxy"`
	// ProxyUDP is a STUN answer through hx-diag's SOCKS5 UDP (leak_udp.go).
	ProxyUDP    LeakExit `json:"proxyUdp"`
	DNSResolver string   `json:"dnsResolver"`
}

// LeakProcess is one program's live connections in hx-pxy's data plane.
type LeakProcess struct {
	Process     string `json:"process"`
	Connections int    `json:"connections"`
	Direct      int    `json:"direct"`
	UDPFallback int    `json:"udpFallback"`
}

type LeakCheckResult struct {
	Leaking bool `json:"leaking"`
	// TUNOwner is who routes this host's traffic: hx-pxy, a foreign TUN
	// (Clash Verge) or none; StrictActive is strict mode in effect.
	TUNOwner     string        `json:"tunOwner"`
	ForeignTUN   []string      `json:"foreignTun"`
	StrictMode   StrictMode    `json:"strictMode"`
	StrictActive bool          `json:"strictActive"`
	Path         []LeakHop     `json:"path"`
	Findings     []LeakFinding `json:"findings"`
	Exits        LeakExits     `json:"exits"`
	Routes       []LeakRoute   `json:"routes"`
	Locale       LeakLocale    `json:"locale"`
	Processes    []LeakProcess `json:"processes"`
	// Protocols is the path once per protocol (leak_protocols.go).
	Protocols []LeakProtocol `json:"protocols"`
	CheckedAt time.Time      `json:"checkedAt"`
}

// leakFacts is everything the probes measured, the input of the pure fold.
type leakFacts struct {
	owner        string
	strictActive bool
	static       []LeakFinding
	exits        LeakExits
	proxyRule    string
	proxyChains  []string
	routeV4      LeakRoute
	routeV6      LeakRoute
	locale       LeakLocale
	connections  []Connection
	more         leakMoreFacts
}

// LeakCheck runs the audit and the probes once. Only one runs at a time.
/*
泄露检测: 静态审计 + 经 hx-diag 入口实测, 严格模式开关
.agents/notes/implemented/feature/2026-12-29-client-leak-check-strict-mode.md
*/
func (s *Service) LeakCheck(ctx context.Context) (LeakCheckResult, error) {
	if !s.leakMu.TryLock() {
		return LeakCheckResult{}, ErrLeakCheckBusy
	}
	defer s.leakMu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, leakCheckTimeout)
	defer cancel()
	settings, err := s.Settings(ctx)
	if err != nil {
		return LeakCheckResult{}, err
	}
	document, err := s.ClientDocument(ctx)
	if err != nil {
		// No usable profile: the switches alone still say a lot.
		document = Document{TUN: settings.TUN, Strict: settings.StrictMode, Config: map[string]any{}}
	}
	facts := leakFacts{owner: LeakOwnerNone}
	var foreign []string
	running := s.dataplane != nil && s.dataplane.ClientStatus().Running
	if s.dataplane != nil {
		foreign = s.dataplane.TUNAvailability(ctx).Foreign
	}
	document.TUN = running && s.dataplane.ClientStatus().TUN.InDocument
	switch {
	case document.TUN:
		facts.owner = LeakOwnerHX
	case len(foreign) > 0:
		facts.owner = LeakOwnerForeign
	}
	facts.strictActive = document.Strict.Active(document.TUN)
	facts.static = auditLeaks(document)
	if facts.owner == LeakOwnerForeign {
		facts.static = foreignAudit(facts.static, foreign)
	}

	var wait sync.WaitGroup
	run := func(probe func()) {
		wait.Add(1)
		go func() { defer wait.Done(); probe() }()
	}
	run(func() { facts.exits.Self = traceExit(ctx, leakTargets.self, "", "tcp4", nil) })
	run(func() { facts.exits.SelfIPv6 = traceExit(ctx, leakTargets.ipv6, "", "tcp6", nil) })
	run(func() { facts.exits.SelfUDP = stunExit(ctx, leakTargets.stun) })
	run(func() { facts.routeV4 = routeProbe("udp4", leakTargets.routeV4) })
	run(func() { facts.routeV6 = routeProbe("udp6", leakTargets.routeV6) })
	run(func() { facts.locale = localeProbe() })
	if running {
		run(func() { facts.exits.DNSResolver = s.leakDNSEcho(ctx) })
		run(func() { facts.exits.Proxy, facts.proxyRule, facts.proxyChains = s.leakProxyExit(ctx, settings) })
		run(func() { facts.exits.ProxyUDP, facts.more.udpRule, facts.more.udpChains = s.leakProxyUDP(ctx, settings) })
	} else {
		facts.exits.Proxy = LeakExit{Skipped: true, Error: "hx-pxy 数据面未运行"}
		facts.exits.ProxyUDP = facts.exits.Proxy
	}
	run(func() { facts.more.systemDNS = systemResolvers() })
	facts.more.tunMTU = tunMTU(document.Config)
	wait.Wait()
	if running {
		if snapshot, err := s.dataplane.Connections(ctx); err == nil {
			facts.connections = snapshot.Items
		}
		facts.more.doh, facts.more.nodeUDP = s.leakRoutes(ctx, settings.Mode, facts.nodeChains())
	}
	result := foldLeakCheck(facts)
	result.ForeignTUN = append([]string{}, foreign...)
	result.StrictMode = settings.StrictMode
	result.CheckedAt = time.Now().UTC()
	return result, nil
}

// leakProxyExit fetches the trace through the hx-diag listener when it is
// open; opening it would apply a new document, which the check never does.
func (s *Service) leakProxyExit(ctx context.Context, settings Settings) (LeakExit, string, []string) {
	if settings.Ports.Diagnose <= 0 {
		return LeakExit{Skipped: true, Error: "诊断入口还没打开 (跑一次诊断后可测代理出口)"}, "", nil
	}
	address := net.JoinHostPort("127.0.0.1", strconv.Itoa(settings.Ports.Diagnose))
	var rule string
	var chains []string
	exit := traceExit(ctx, leakTargets.proxy, address, "", func(source string) {
		snapshot, err := s.dataplane.Connections(ctx)
		if err != nil {
			return
		}
		if found, ok := findDiagnoseConnection(snapshot.Items, source, "claude.ai"); ok {
			rule, chains = strings.TrimSpace(found.Rule+" "+found.RulePayload), found.Chains
		}
	})
	return exit, rule, chains
}

// leakDNSEcho asks the data plane's resolver for Akamai's whoami name,
// whose A record is the address of the resolver that asked.
func (s *Service) leakDNSEcho(ctx context.Context) string {
	answers, err := s.dataplane.DNSQuery(ctx, leakDNSEchoHost)
	if err != nil || len(answers) == 0 || anyFakeIP(answers) {
		return ""
	}
	return answers[0]
}

// foreignAudit replaces the TUN-dependent static findings while another
// client owns the TUN: hx-pxy's document says nothing about that path.
func foreignAudit(findings []LeakFinding, foreign []string) []LeakFinding {
	out := make([]LeakFinding, 0, len(findings))
	for _, finding := range findings {
		switch finding.ID {
		case LeakTUNOff:
			finding.Severity, finding.Title = LeakOK, "别的客户端占着 TUN"
			finding.Detail = "TUN 由 " + strings.Join(foreign, ", ") + " 管理; 以下按实测报告它的路径, hx-pxy 不改动它"
		case LeakUDPFallbackDirect, LeakIPv6Bypass, LeakDNSTCPUnhijacked:
			continue
		}
		out = append(out, finding)
	}
	return out
}

// foldLeakCheck turns the measured facts into findings and the path. Pure.
func foldLeakCheck(facts leakFacts) LeakCheckResult {
	findings := append([]LeakFinding{}, facts.static...)
	add := func(id, hop, severity, title, detail string) {
		findings = append(findings, LeakFinding{ID: id, Hop: hop, Severity: severity, Title: title, Detail: detail})
	}
	tunned := facts.owner != LeakOwnerNone
	self, proxy := facts.exits.Self, facts.exits.Proxy

	v4 := facts.routeV4
	switch {
	case v4.Error != "":
		add(LeakRouteV4, LeakHopTUN, LeakWarn, "IPv4 路由", "查不到路由: "+v4.Error)
	case tunLike(v4.Interface):
		add(LeakRouteV4, LeakHopTUN, LeakOK, "IPv4 进 TUN", "内核把公网 IPv4 发往 "+v4.Interface)
	case tunned:
		add(LeakRouteV4, LeakHopTUN, LeakLeak, "IPv4 没进 TUN", "内核把公网 IPv4 发往 "+ifaceText(v4))
	default:
		add(LeakRouteV4, LeakHopTUN, LeakWarn, "IPv4 走物理网卡", "没有 TUN, 内核把公网 IPv4 发往 "+ifaceText(v4))
	}

	v6 := facts.routeV6
	switch {
	case v6.Error != "":
		add(LeakRouteV6, LeakHopTUN, LeakOK, "没有 IPv6 出口", "公网 IPv6 不可达, 不会经 IPv6 泄露")
	case tunLike(v6.Interface):
		add(LeakRouteV6, LeakHopTUN, LeakOK, "IPv6 进 TUN", "内核把公网 IPv6 发往 "+v6.Interface)
	case tunned:
		detail := "内核把公网 IPv6 发往 " + ifaceText(v6) + ", 绕过 TUN 直连"
		if facts.exits.SelfIPv6.OK {
			detail += "; 对外地址 " + describeExit(facts.exits.SelfIPv6)
		}
		add(LeakRouteV6, LeakHopTUN, LeakLeak, "IPv6 绕过 TUN", detail)
	default:
		add(LeakRouteV6, LeakHopTUN, LeakWarn, "IPv6 直连", "没有 TUN, 公网 IPv6 发往 "+ifaceText(v6))
	}

	udp := facts.exits.SelfUDP
	switch {
	case facts.owner == LeakOwnerHX:
		add(LeakUDPExit, LeakHopExit, LeakOK, "UDP 基线", "hx-pxyd 自身按规则直连, STUN 看到的是真实出口: "+describeExit(udp))
	case !udp.OK:
		add(LeakUDPExit, LeakHopExit, LeakOK, "UDP 不直连", "STUN "+udp.Error)
	case facts.owner == LeakOwnerNone && proxy.OK && udp.IP != proxy.IP:
		add(LeakUDPExit, LeakHopExit, LeakLeak, "WebRTC 会露出真实 IP",
			fmt.Sprintf("没有 TUN 时系统代理只管 TCP: 网页经代理出口 %s, UDP (STUN) 直连出口 %s; 打开 TUN 或在浏览器里限制 WebRTC", proxy.IP, udp.IP))
	case self.OK && udp.IP != self.IP:
		add(LeakUDPExit, LeakHopExit, LeakLeak, "UDP 与 TCP 出口不同",
			fmt.Sprintf("STUN 看到 %s, TCP 出口 %s; WebRTC 会露出 UDP 这一路的地址", udp.IP, describeExit(self)))
	default:
		add(LeakUDPExit, LeakHopExit, LeakOK, "UDP 与 TCP 同出口", "STUN 看到 "+udp.IP)
	}

	switch {
	case proxy.Skipped:
		add(LeakProxyExit, LeakHopExit, LeakWarn, "代理出口未测", proxy.Error)
	case !proxy.OK:
		add(LeakProxyExit, LeakHopExit, LeakWarn, "代理出口", "claude.ai 经 hx-pxy 失败: "+proxy.Error)
	case facts.owner == LeakOwnerHX && self.OK && proxy.IP == self.IP:
		add(LeakProxyExit, LeakHopExit, LeakLeak, "claude.ai 走了直连",
			"经规则的出口与本机真实出口都是 "+proxy.IP+chainText(facts.proxyRule, facts.proxyChains))
	default:
		add(LeakProxyExit, LeakHopExit, LeakOK, "claude.ai 出口", describeExit(proxy)+chainText(facts.proxyRule, facts.proxyChains))
	}

	if resolver := facts.exits.DNSResolver; resolver != "" {
		severity := LeakOK
		if worstOf(facts.static, LeakDNSUpstreamDirect) != LeakOK {
			severity = LeakWarn
		}
		add(LeakDNSResolver, LeakHopDNS, severity, "DNS 解析器", "上游解析器以 "+resolver+" 对外查询")
	}

	exitCountry := proxy.Location
	if exitCountry == "" && facts.owner == LeakOwnerForeign {
		exitCountry = self.Location
	}
	switch locale := facts.locale; {
	case exitCountry == "" || locale.Country == "":
		add(LeakTimeZone, LeakHopApp, LeakOK, "时区", firstNonEmpty(locale.TimeZone, "未知")+" · "+firstNonEmpty(locale.Language, "未知语言"))
	case !strings.EqualFold(exitCountry, locale.Country):
		add(LeakTimeZone, LeakHopApp, LeakWarn, "时区与出口地区不符",
			fmt.Sprintf("系统时区 %s (%s), 出口在 %s; 网页能读到时区和语言 %s", locale.TimeZone, locale.Country, exitCountry, locale.Language))
	default:
		add(LeakTimeZone, LeakHopApp, LeakOK, "时区与出口一致", locale.TimeZone+" · "+exitCountry)
	}

	processes, fallback, skipped := leakProcesses(facts.connections)
	switch {
	case skipped:
		add(LeakProcessesUDP, LeakHopApp, LeakLeak, "有程序的 UDP 落到直连",
			strings.Join(fallback, ", ")+" 的 UDP 被节点跳过 (不支持 UDP), 落到 Mihomo 内置的 DIRECT")
	case len(fallback) > 0:
		add(LeakProcessesUDP, LeakHopApp, LeakWarn, "有程序的 UDP 走兜底直连",
			strings.Join(fallback, ", ")+" 的 UDP 命中 MATCH,DIRECT")
	case facts.connections != nil:
		add(LeakProcessesUDP, LeakHopApp, LeakOK, "每进程路径", fmt.Sprintf("%d 个程序, 没有 UDP 落到兜底直连", len(processes)))
	}

	findings, protocols := foldProtocols(facts, findings)
	result := LeakCheckResult{
		TUNOwner: facts.owner, StrictActive: facts.strictActive, Findings: findings, Protocols: protocols,
		Exits: facts.exits, Routes: []LeakRoute{facts.routeV4, facts.routeV6}, Locale: facts.locale,
		Processes: processes, ForeignTUN: []string{},
	}
	for _, finding := range findings {
		if finding.Severity == LeakLeak {
			result.Leaking = true
		}
	}
	result.Path = leakPath(facts, findings)
	return result
}

// leakPath draws app → TUN → rule → group → node → exit, each hop carrying
// the worst finding pinned on it (dns findings colour the rule hop).
func leakPath(facts leakFacts, findings []LeakFinding) []LeakHop {
	chains := facts.proxyChains
	group, node := "—", "—"
	if len(chains) > 0 {
		node, group = chains[0], chains[len(chains)-1]
	}
	tunLabel := "无 TUN"
	switch facts.owner {
	case LeakOwnerHX:
		tunLabel = "hx-pxy TUN"
	case LeakOwnerForeign:
		tunLabel = "其他客户端的 TUN"
	}
	exit := facts.exits.Proxy
	if !exit.OK {
		exit = facts.exits.Self
	}
	hops := []LeakHop{
		{Hop: LeakHopApp, Label: "程序"},
		{Hop: LeakHopTUN, Label: tunLabel},
		{Hop: LeakHopRule, Label: firstNonEmpty(facts.proxyRule, "规则")},
		{Hop: LeakHopGroup, Label: group},
		{Hop: LeakHopNode, Label: node},
		{Hop: LeakHopExit, Label: firstNonEmpty(describeExit(exit), "出口")},
	}
	for index := range hops {
		hops[index].Severity = worstOnHop(findings, hops[index].Hop)
		if hops[index].Hop == LeakHopRule {
			hops[index].Severity = worse(hops[index].Severity, worstOnHop(findings, LeakHopDNS))
		}
	}
	return hops
}

// leakProcesses groups the live connections by program; fallback lists the
// programs with UDP that ended in DIRECT without a rule of its own (Mihomo's
// built-in fallback or MATCH,DIRECT), skipped is true when some of it was the
// built-in fallback (no rule at all: every matching policy lacked UDP).
// hx-pxyd and hxoad are DIRECT on purpose.
func leakProcesses(connections []Connection) ([]LeakProcess, []string, bool) {
	skipped := false
	byName := map[string]*LeakProcess{}
	for _, connection := range connections {
		if connection.Inbound == DiagnoseListener {
			continue // the check's own probes
		}
		name := firstNonEmpty(connection.Process, "未知")
		entry := byName[name]
		if entry == nil {
			entry = &LeakProcess{Process: name}
			byName[name] = entry
		}
		entry.Connections++
		direct := len(connection.Chains) > 0 && connection.Chains[0] == "DIRECT"
		if direct {
			entry.Direct++
		}
		rule := strings.ToLower(connection.Rule)
		if direct && strings.EqualFold(connection.Network, "udp") && (rule == "" || rule == "match") &&
			name != "hx-pxyd" && name != "hxoad" {
			entry.UDPFallback++
			skipped = skipped || rule == ""
		}
	}
	processes := make([]LeakProcess, 0, len(byName))
	var fallback []string
	for _, entry := range byName {
		processes = append(processes, *entry)
		if entry.UDPFallback > 0 {
			fallback = append(fallback, entry.Process)
		}
	}
	slices.SortFunc(processes, func(a, b LeakProcess) int {
		if a.Connections != b.Connections {
			return b.Connections - a.Connections
		}
		return strings.Compare(a.Process, b.Process)
	})
	slices.Sort(fallback)
	return processes[:min(len(processes), leakProcessLimit)], fallback, skipped
}

var severityRank = map[string]int{LeakOK: 0, LeakWarn: 1, LeakLeak: 2}

func worse(a, b string) string {
	if severityRank[b] > severityRank[a] {
		return b
	}
	return a
}

func worstOnHop(findings []LeakFinding, hop string) string {
	worst := LeakOK
	for _, finding := range findings {
		if finding.Hop == hop {
			worst = worse(worst, finding.Severity)
		}
	}
	return worst
}

func worstOf(findings []LeakFinding, id string) string {
	for _, finding := range findings {
		if finding.ID == id {
			return finding.Severity
		}
	}
	return LeakOK
}

func ifaceText(route LeakRoute) string {
	return firstNonEmpty(route.Interface, "?") + " (" + route.Source + ")"
}

func chainText(rule string, chains []string) string {
	if rule == "" && len(chains) == 0 {
		return ""
	}
	reversed := slices.Clone(chains)
	slices.Reverse(reversed)
	return " · " + strings.TrimSpace(rule+" → "+strings.Join(reversed, " → "))
}

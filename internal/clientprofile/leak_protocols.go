package clientprofile

import (
	"context"
	"fmt"
	"net/netip"
	"os"
	"slices"
	"strconv"
	"strings"
)

// The per-protocol half of the leak check (CLIENT_API §3.11): the path
// app → TUN → rule → group → node → exit drawn once per protocol (TCP, UDP,
// QUIC, DNS, DoH/DoT, IPv6), each with its own verdict, plus the findings
// only these rows measure: the proxied UDP exit, the system resolver, where
// the browsers' encrypted DNS goes, and the TCP fingerprint hint.

// Finding IDs of this file.
const (
	LeakProxyUDP    = "proxy_udp"
	LeakDNSSystem   = "dns_system"
	LeakDoHRoute    = "doh_route"
	LeakFingerprint = "fingerprint"
)

// Protocol row IDs, in drawing order.
const (
	LeakProtoTCP  = "tcp"
	LeakProtoUDP  = "udp"
	LeakProtoQUIC = "quic"
	LeakProtoDNS  = "dns"
	LeakProtoDoH  = "doh"
	LeakProtoIPv6 = "ipv6"
)

// LeakProtocol is one protocol's path. Chain runs from the rule's target to
// the exit node; NodeUDP is whether that node carries UDP, when known.
type LeakProtocol struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Rule     string   `json:"rule"`
	Chain    []string `json:"chain"`
	NodeUDP  *bool    `json:"nodeUdp,omitempty"`
	Exit     string   `json:"exit"`
	Severity string   `json:"severity"`
	Detail   string   `json:"detail"`
}

// leakDoHTarget is an encrypted DNS endpoint a browser or OS dials.
type leakDoHTarget struct {
	label, host string
	port        int
}

var leakDoHTargets = []leakDoHTarget{
	{"Chrome DoH", "dns.google", 443},
	{"Firefox DoH", "mozilla.cloudflare-dns.com", 443},
	{"DoT", "1.1.1.1", 853},
}

// leakDoH is where the rules send one encrypted DNS endpoint.
type leakDoH struct {
	Label, Rule, Exit string
	Chain             []string
	Undecided         int
}

// leakMoreFacts are the measurements of this file, kept beside leakFacts.
type leakMoreFacts struct {
	udpRule   string
	udpChains []string
	nodeUDP   *bool
	systemDNS []string
	doh       []leakDoH
	tunMTU    int
}

// leakRoutes reads the rule table and the groups once and answers the DoH
// endpoints' routes and whether the node of chains carries UDP.
func (s *Service) leakRoutes(ctx context.Context, mode Mode, chains []string) ([]leakDoH, *bool) {
	groupList, err := s.dataplane.ClientGroups(ctx)
	if err != nil {
		return nil, nil
	}
	groups := make(map[string]Group, len(groupList))
	for _, group := range groupList {
		groups[group.Name] = group
	}
	nodeUDP := memberUDP(groupList, chains)
	if mode == ModeDirect {
		return nil, nodeUDP
	}
	rules, err := s.dataplane.ClientRules(ctx)
	if err != nil {
		return nil, nodeUDP
	}
	out := make([]leakDoH, 0, len(leakDoHTargets))
	for _, target := range leakDoHTargets {
		entry := leakDoH{Label: target.label + " " + target.host}
		rule, undecided := staticMatch(rules, target.host, target.port)
		entry.Undecided = undecided
		if rule == nil {
			out = append(out, entry)
			continue
		}
		entry.Rule = strings.TrimSpace(rule.Type + " " + rule.Payload)
		hops, exit := walkChain(groups, rule.Proxy)
		for _, hop := range hops {
			entry.Chain = append(entry.Chain, hop.Name)
		}
		entry.Exit = firstNonEmpty(exit, rule.Proxy)
		out = append(out, entry)
	}
	return out, nodeUDP
}

// nodeChains is the TCP probe's chain, or the STUN probe's when the TCP probe
// failed and the STUN one went through a node (not DIRECT or REJECT).
func (f leakFacts) nodeChains() []string {
	if len(f.proxyChains) > 0 {
		return f.proxyChains
	}
	if chains := f.more.udpChains; len(chains) > 0 && !slices.Contains([]string{"DIRECT", "REJECT", "REJECT-DROP"}, chains[0]) {
		return chains
	}
	return nil
}

// memberUDP finds the exit node of Mihomo's chains (exit first) among the
// groups' members and reports its udp flag.
func memberUDP(groups []Group, chains []string) *bool {
	if len(chains) == 0 {
		return nil
	}
	for _, group := range groups {
		for _, member := range group.All {
			if member.Name == chains[0] {
				udp := member.UDP
				return &udp
			}
		}
	}
	return nil
}

// systemResolvers reads the host's resolv.conf; behind systemd-resolved's
// stub it reads the upstreams resolved itself uses.
func systemResolvers() []string {
	servers := resolvConfServers("/etc/resolv.conf")
	if len(servers) == 1 && servers[0] == "127.0.0.53" {
		if upstream := resolvConfServers("/run/systemd/resolve/resolv.conf"); len(upstream) > 0 {
			return upstream
		}
	}
	return servers
}

func resolvConfServers(path string) []string {
	content, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var servers []string
	for _, line := range strings.Split(string(content), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[0] == "nameserver" && !slices.Contains(servers, fields[1]) {
			servers = append(servers, fields[1])
		}
	}
	return servers
}

// foldProtocols adds this file's findings and draws the protocol rows.
func foldProtocols(facts leakFacts, findings []LeakFinding) ([]LeakFinding, []LeakProtocol) {
	more := facts.more
	add := func(id, hop, severity, title, detail string) {
		findings = append(findings, LeakFinding{ID: id, Hop: hop, Severity: severity, Title: title, Detail: detail})
	}
	exits := facts.exits
	via := udpVia(exits.ProxyUDP, exits.Proxy, exits.Self, more.udpChains, facts.strictActive)
	nodeText, node := "", ""
	if chains := facts.nodeChains(); len(chains) > 0 {
		node = chains[0]
	}
	if more.nodeUDP != nil && !*more.nodeUDP && node != "" {
		nodeText = "; 节点 " + node + " 不支持 UDP"
	}
	// the profile's nodes without UDP only leak once one is chosen: the node in use carries UDP, so it is a risk
	if more.nodeUDP != nil && *more.nodeUDP && node != "" {
		for i := range findings {
			if findings[i].ID == LeakUDPFallbackDirect && findings[i].Severity == LeakLeak {
				findings[i].Severity, findings[i].Title = LeakWarn, "换节点时 UDP 会落到直连"
				findings[i].Detail = "当前节点 " + node + " 支持 UDP; " + findings[i].Detail
			}
		}
	}
	switch {
	case exits.ProxyUDP.Skipped:
		add(LeakProxyUDP, LeakHopNode, LeakWarn, "UDP 经代理未测", exits.ProxyUDP.Error)
	case via == UDPViaNode:
		detail := "STUN (WebRTC 用的协议) 经节点, 对方看到 " + describeExit(exits.ProxyUDP)
		severity := LeakOK
		if exits.Proxy.OK && exits.Proxy.IP != exits.ProxyUDP.IP {
			severity, detail = LeakWarn, detail+", 与 TCP 出口 "+exits.Proxy.IP+" 不同 (节点 UDP 与 TCP 出口分开)"
		}
		add(LeakProxyUDP, LeakHopNode, severity, "UDP 经节点", detail)
	case via == UDPViaDirect:
		fix := "换支持 UDP 的节点, 或打开 TUN 与严格模式改为拒绝"
		if facts.owner == LeakOwnerHX && !facts.strictActive {
			fix = "打开严格模式改为拒绝, 或换支持 UDP 的节点"
		}
		seen := "对方看到 " + exits.ProxyUDP.IP
		if !exits.ProxyUDP.OK {
			seen = "没有应答 (出口未知)"
		}
		add(LeakProxyUDP, LeakHopNode, LeakLeak, "UDP 落到直连",
			"STUN 经规则后走了 DIRECT, "+seen+nodeText+"; WebRTC 与 QUIC 会露出真实 IP; "+fix)
	case via == UDPViaRejected:
		add(LeakProxyUDP, LeakHopNode, LeakOK, "UDP 被拒绝", "严格模式拒绝了节点带不了的 UDP: WebRTC 没有 UDP 候选, QUIC 回落 TCP"+nodeText)
	default:
		add(LeakProxyUDP, LeakHopNode, LeakWarn, "UDP 经代理不通", exits.ProxyUDP.Error+nodeText)
	}

	switch servers := more.systemDNS; {
	case len(servers) == 0:
	case facts.owner == LeakOwnerHX:
		add(LeakDNSSystem, LeakHopDNS, LeakOK, "系统 DNS 被劫持", "发往 "+strings.Join(servers, ", ")+" 的 53 端口查询进 TUN, 由 Mihomo 解析")
	case facts.owner == LeakOwnerForeign:
		add(LeakDNSSystem, LeakHopDNS, LeakOK, "系统 DNS", strings.Join(servers, ", ")+" (由占着 TUN 的客户端处理)")
	case allLoopback(servers):
		add(LeakDNSSystem, LeakHopDNS, LeakWarn, "系统 DNS 在本机", strings.Join(servers, ", ")+" 是本机解析器, 它的上游不经代理")
	default:
		add(LeakDNSSystem, LeakHopDNS, LeakWarn, "系统 DNS 明文直连",
			"没有 TUN, 程序按 "+strings.Join(servers, ", ")+" 走明文 53 直连; 运营商或解析器看到查询的域名")
	}

	var direct []string
	for _, route := range more.doh {
		if strings.EqualFold(route.Exit, "DIRECT") {
			direct = append(direct, route.Label)
		}
	}
	switch {
	case len(more.doh) == 0:
	case len(direct) > 0:
		add(LeakDoHRoute, LeakHopDNS, LeakWarn, "加密 DNS 直连",
			strings.Join(direct, ", ")+" 按规则直连: 内容加密, 但解析器看到真实 IP")
	default:
		add(LeakDoHRoute, LeakHopDNS, LeakOK, "加密 DNS 走代理", "浏览器 DoH 与 DoT 端点都按规则经代理或被拒")
	}

	mtu := "默认"
	if more.tunMTU > 0 {
		mtu = strconv.Itoa(more.tunMTU)
	}
	add(LeakFingerprint, LeakHopExit, LeakOK, "TCP 指纹",
		"经代理时网站看到的 TCP/IP 指纹 (TTL, MSS, 窗口) 来自节点的系统, 不是本机; 浏览器 UA 写的系统与它不同是正常的代理特征 · TUN MTU "+mtu)

	return findings, protocolRows(facts, findings, via)
}

func protocolRows(facts leakFacts, findings []LeakFinding, via string) []LeakProtocol {
	exits, more := facts.exits, facts.more
	row := func(id, name, rule string, chains []string, exit string, ids ...string) LeakProtocol {
		// the worst finding names the row; on a tie the first id, the row's own
		severity, detail := LeakOK, ""
		for _, id := range ids {
			for _, finding := range findings {
				if finding.ID == id && (detail == "" || severityRank[finding.Severity] > severityRank[severity]) {
					severity, detail = finding.Severity, finding.Title+": "+finding.Detail
				}
			}
		}
		reversed := slices.Clone(chains)
		slices.Reverse(reversed)
		return LeakProtocol{ID: id, Name: name, Rule: rule, Chain: append([]string{}, reversed...), Exit: exit, Severity: severity, Detail: detail}
	}
	rows := []LeakProtocol{
		row(LeakProtoTCP, "TCP (网页, API)", facts.proxyRule, facts.proxyChains, describeExit(exits.Proxy), LeakProxyExit, LeakRouteV4),
	}
	udp := row(LeakProtoUDP, "UDP (WebRTC, STUN)", more.udpRule, more.udpChains, describeExit(exits.ProxyUDP),
		LeakProxyUDP, LeakUDPExit, LeakUDPFallbackDirect, LeakProcessesUDP)
	udp.NodeUDP = more.nodeUDP
	rows = append(rows, udp)

	quic := LeakProtocol{ID: LeakProtoQUIC, Name: "QUIC (HTTP/3)", Rule: udp.Rule, Chain: udp.Chain, Exit: udp.Exit, NodeUDP: more.nodeUDP}
	switch {
	case facts.owner == LeakOwnerNone:
		quic.Severity, quic.Detail = LeakOK, "没有 TUN: 浏览器经系统代理时不用 QUIC, 走 TCP"
	case via == UDPViaRejected:
		quic.Severity, quic.Detail = LeakOK, "UDP 443 被拒, 浏览器回落 HTTP/2 经 TCP 代理"
	default:
		quic.Severity, quic.Detail = udp.Severity, "QUIC 是 UDP 443, 与上一行同路: "+udp.Detail
	}
	rows = append(rows, quic)

	hijack := ""
	if facts.owner == LeakOwnerHX {
		hijack = "dns-hijack"
	}
	rows = append(rows, row(LeakProtoDNS, "DNS (明文 53)", hijack, nil, exits.DNSResolver,
		LeakDNSSystem, LeakDNSResolver, LeakDNSUpstreamDirect, LeakDNSTCPUnhijacked))
	if len(more.doh) > 0 {
		first := more.doh[0]
		doh := row(LeakProtoDoH, "DoH / DoT", first.Rule, nil, first.Exit, LeakDoHRoute)
		doh.Chain = append([]string{}, first.Chain...)
		rows = append(rows, doh)
	}
	rows = append(rows, row(LeakProtoIPv6, "IPv6", "", nil, describeExit(exits.SelfIPv6), LeakRouteV6, LeakIPv6Bypass))
	return rows
}

func allLoopback(servers []string) bool {
	for _, server := range servers {
		if addr, err := netip.ParseAddr(server); err != nil || !addr.IsLoopback() {
			return false
		}
	}
	return true
}

// tunMTU reads tun.mtu of the composed document, 0 when unset.
func tunMTU(config map[string]any) int {
	tun, _ := config["tun"].(map[string]any)
	if value, err := strconv.Atoi(fmt.Sprint(tun["mtu"])); err == nil {
		return value
	}
	return 0
}

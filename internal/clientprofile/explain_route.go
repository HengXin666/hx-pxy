package clientprofile

import (
	"fmt"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
)

// The pure half of the route explanation (explain.go): matching a host
// against the running rule table, walking a rule's target through the
// groups' selections to the exit, and the one-line verdict. No I/O here, so
// the tests drive it with synthetic tables.

// Route bases: where the rule and chain of an explanation came from.
const (
	// RouteBasisConnection: a live connection to the host was in the data
	// plane's table; the data plane's own match.
	RouteBasisConnection = "connection"
	// RouteBasisProbe: a CONNECT through the diagnosis listener made the data
	// plane match and dial just now.
	RouteBasisProbe = "probe"
	// RouteBasisStatic: matched here against the rule table; rule sets, GEOIP
	// and the like cannot be decided here (Uncertain).
	RouteBasisStatic = "static"
	// RouteBasisMode: the mode decides (global or direct), not a rule.
	RouteBasisMode = "mode"
)

// Route verdicts (RouteExplanation.Verdict); front ends read the code, the
// summary is for people.
const (
	RouteOK       = "ok"
	RouteDirect   = "direct"
	RouteRejected = "rejected"
	RouteNodeDown = "node_down"
	RouteNodeSlow = "node_slow"
	RouteUnknown  = "unknown"
)

// maxChainHops bounds the walk through group selections (a cycle or a very
// deep nesting ends there).
const maxChainHops = 16

// RouteRule is the rule that decides the route; Index counts from 1 in the
// running rule table, 0 when the rule was not found in it.
type RouteRule struct {
	Index   int    `json:"index"`
	Type    string `json:"type"`
	Payload string `json:"payload"`
	Proxy   string `json:"proxy"`
	Source  string `json:"source,omitempty"`
}

// RouteHop is one group on the way from the rule's target to the exit.
type RouteHop struct {
	Name    string `json:"name"`
	Type    string `json:"type"`
	Now     string `json:"now"`
	Members int    `json:"members"`
	Alive   int    `json:"alive"`
}

// RouteNode is the exit node and its health. DelayMs is the fresh URL test
// (0 with Alive false = timeout or failure); CachedDelayMs is the data
// plane's last recorded delay for it.
type RouteNode struct {
	Name          string `json:"name"`
	Type          string `json:"type,omitempty"`
	Tested        bool   `json:"tested"`
	Alive         bool   `json:"alive"`
	DelayMs       int    `json:"delayMs"`
	CachedDelayMs int    `json:"cachedDelayMs"`
	Error         string `json:"error,omitempty"`
}

// RouteDNS is the data plane's answer for the host; FakeIP means the
// answers are Mihomo fake-ip addresses (the real resolve happens at the node
// or at dial time).
type RouteDNS struct {
	Skipped bool     `json:"skipped,omitempty"`
	Answers []string `json:"answers"`
	FakeIP  bool     `json:"fakeIp"`
	Error   string   `json:"error,omitempty"`
}

// RouteExplanation answers "which rule, group chain and exit does this host
// take now, and is that exit alive" (GET /explain, MCP explain_route).
type RouteExplanation struct {
	Host  string `json:"host"`
	Port  int    `json:"port"`
	Mode  Mode   `json:"mode"`
	Basis string `json:"basis"`
	// Rule is nil when no rule decides (mode global / direct, or nothing
	// matched).
	Rule *RouteRule `json:"rule"`
	// Uncertain: the static match passed rules it cannot decide
	// (UndecidedRules of them) before the one it reports.
	Uncertain      bool       `json:"uncertain"`
	UndecidedRules int        `json:"undecidedRules"`
	Chain          []RouteHop `json:"chain"`
	// Exit is the final node, or DIRECT / REJECT; empty when unknown.
	Exit string `json:"exit"`
	// Node is nil when the exit is no node (DIRECT, REJECT, unknown).
	Node    *RouteNode `json:"node"`
	DNS     RouteDNS   `json:"dns"`
	Verdict string     `json:"verdict"`
	Summary string     `json:"summary"`
	// Notes are short facts about how the answer was reached (no probe, a
	// chain that disagrees with the selections ...).
	Notes []string `json:"notes"`
}

// normalizeRuleType folds Mihomo's runtime spelling (DomainSuffix) and the
// config spelling (DOMAIN-SUFFIX) to one key.
func normalizeRuleType(ruleType string) string {
	return strings.ToUpper(strings.NewReplacer("-", "", "_", "").Replace(strings.TrimSpace(ruleType)))
}

// ruleDecision is what a static match of one rule against a host says.
type ruleDecision int

const (
	ruleNoMatch   ruleDecision = iota
	ruleMatch                  // the rule matches
	ruleUndecided              // cannot be told here (rule set, GEOIP, IP rule for a domain ...)
	ruleCaller                 // depends on the calling program (process, inbound, source); skipped as a normal app
)

// matchRule decides one rule for host:port statically.
func matchRule(rule Rule, host string, port int) ruleDecision {
	payload := strings.ToLower(strings.TrimSpace(rule.Payload))
	addr, parseErr := netip.ParseAddr(host)
	isIP := parseErr == nil
	switch normalizeRuleType(rule.Type) {
	case "MATCH", "FINAL":
		return ruleMatch
	case "DOMAIN":
		return decide(!isIP && host == payload)
	case "DOMAINSUFFIX":
		return decide(!isIP && (host == payload || strings.HasSuffix(host, "."+payload)))
	case "DOMAINKEYWORD":
		return decide(!isIP && payload != "" && strings.Contains(host, payload))
	case "DOMAINREGEX":
		if isIP {
			return ruleNoMatch
		}
		if len(rule.Payload) > 512 {
			return ruleUndecided
		}
		expression, err := regexp.Compile(rule.Payload)
		if err != nil {
			return ruleUndecided
		}
		return decide(expression.MatchString(host))
	case "IPCIDR", "IPCIDR6":
		if !isIP {
			return ruleUndecided // the data plane may resolve the domain for it
		}
		prefix, err := netip.ParsePrefix(payload)
		if err != nil {
			return ruleUndecided
		}
		return decide(prefix.Contains(addr.Unmap()))
	case "DSTPORT":
		return matchPort(payload, port)
	case "PROCESSNAME", "PROCESSPATH", "PROCESSNAMEREGEX", "PROCESSPATHREGEX", "UID",
		"INNAME", "INTYPE", "INUSER", "INPORT", "SRCIPCIDR", "SRCPORT", "SRCGEOIP", "SRCIPASN", "SRCIPSUFFIX", "DSCP":
		return ruleCaller
	default: // RULE-SET, GEOSITE, GEOIP, IP-ASN, NETWORK, AND / OR / NOT, SUB-RULE ...
		return ruleUndecided
	}
}

func decide(matched bool) ruleDecision {
	if matched {
		return ruleMatch
	}
	return ruleNoMatch
}

// matchPort decides DST-PORT payloads such as 443, 80/443 or 8000-9000.
func matchPort(payload string, port int) ruleDecision {
	if port <= 0 {
		return ruleUndecided
	}
	for _, part := range strings.FieldsFunc(payload, func(r rune) bool { return r == '/' || r == ',' }) {
		low, high, ranged := strings.Cut(strings.TrimSpace(part), "-")
		from, err := strconv.Atoi(strings.TrimSpace(low))
		if err != nil {
			return ruleUndecided
		}
		to := from
		if ranged {
			if to, err = strconv.Atoi(strings.TrimSpace(high)); err != nil {
				return ruleUndecided
			}
		}
		if port >= from && port <= to {
			return ruleMatch
		}
	}
	return ruleNoMatch
}

// staticMatch walks the rule table in order and answers the first rule that
// surely matches, with how many undecidable rules came before it.
func staticMatch(rules []Rule, host string, port int) (*RouteRule, int) {
	undecided := 0
	for index, rule := range rules {
		switch matchRule(rule, host, port) {
		case ruleMatch:
			return &RouteRule{Index: index + 1, Type: rule.Type, Payload: rule.Payload, Proxy: rule.Proxy, Source: rule.Source}, undecided
		case ruleUndecided:
			undecided++
		}
	}
	return nil, undecided
}

// findRule locates the data plane's reported match (type and payload, the
// target breaking ties) in the rule table.
func findRule(rules []Rule, ruleType, payload, target string) *RouteRule {
	key := normalizeRuleType(ruleType)
	var first *RouteRule
	for index, rule := range rules {
		if normalizeRuleType(rule.Type) != key || rule.Payload != payload {
			continue
		}
		found := &RouteRule{Index: index + 1, Type: rule.Type, Payload: rule.Payload, Proxy: rule.Proxy, Source: rule.Source}
		if target == "" || rule.Proxy == target {
			return found
		}
		if first == nil {
			first = found
		}
	}
	if first != nil {
		return first
	}
	if ruleType == "" {
		return nil
	}
	return &RouteRule{Type: ruleType, Payload: payload, Proxy: target}
}

// walkChain follows group selections from start to the first name that is
// not a group: the hops and the exit.
func walkChain(groups map[string]Group, start string) ([]RouteHop, string) {
	hops := []RouteHop{}
	name := start
	seen := map[string]bool{}
	for len(hops) < maxChainHops {
		if seen[name] {
			return hops, "" // a selection cycle has no exit
		}
		group, isGroup := groups[name]
		if !isGroup {
			break
		}
		seen[name] = true
		hops = append(hops, hopOf(group))
		if group.Now == "" {
			return hops, ""
		}
		name = group.Now
	}
	return hops, name
}

// chainFromObserved turns Mihomo's chains (exit first, rule target last)
// into hops from the target to the exit.
func chainFromObserved(groups map[string]Group, chains []string) ([]RouteHop, string) {
	hops := []RouteHop{}
	if len(chains) == 0 {
		return hops, ""
	}
	for index := len(chains) - 1; index > 0 && len(hops) < maxChainHops; index-- {
		if group, isGroup := groups[chains[index]]; isGroup {
			hops = append(hops, hopOf(group))
		} else {
			hops = append(hops, RouteHop{Name: chains[index]})
		}
	}
	return hops, chains[0]
}

func hopOf(group Group) RouteHop {
	hop := RouteHop{Name: group.Name, Type: group.Type, Now: group.Now, Members: len(group.All)}
	for _, member := range group.All {
		if member.Alive {
			hop.Alive++
		}
	}
	return hop
}

// cachedMember finds the exit among the last hop's members for its type and
// recorded delay.
func cachedMember(groups map[string]Group, hops []RouteHop, exit string) (GroupMember, bool) {
	for index := len(hops) - 1; index >= 0; index-- {
		for _, member := range groups[hops[index].Name].All {
			if member.Name == exit {
				return member, true
			}
		}
	}
	return GroupMember{}, false
}

// routeVerdict names the outcome and says it in one Chinese line.
func routeVerdict(e RouteExplanation) (string, string) {
	path := routePath(e)
	var code, tail string
	switch {
	case e.Mode == ModeDirect:
		return RouteDirect, "当前是直连模式 (direct): 所有流量都不走代理, " + e.Host + " 也直连"
	case e.Exit == "":
		code, tail = RouteUnknown, "没找到出口 (组没有选中成员, 或数据面没有应答)"
	case strings.HasPrefix(strings.ToUpper(e.Exit), "REJECT"):
		code, tail = RouteRejected, "被规则拦截 ("+e.Exit+"), 访问会直接失败"
	case isBuiltinExit(e.Exit):
		code, tail = RouteDirect, "直连, 不经过代理节点; 慢或打不开就是本机网络或目标网站的问题"
	case e.Node == nil || !e.Node.Tested:
		code, tail = RouteOK, "出口节点 "+e.Exit+" 没有测速"
	case !e.Node.Alive:
		code, tail = RouteNodeDown, "出口节点 "+e.Exit+" 现在测不通 (超时或失败), 访问会失败或很慢; "+switchHint(e.Chain)
	case e.Node.DelayMs >= Node204SlowMs:
		code, tail = RouteNodeSlow, fmt.Sprintf("出口节点 %s 能通但延迟 %d ms, 偏慢; %s", e.Exit, e.Node.DelayMs, switchHint(e.Chain))
	default:
		code, tail = RouteOK, fmt.Sprintf("出口节点 %s 可用, 延迟 %d ms", e.Exit, e.Node.DelayMs)
	}
	summary := e.Host + " " + path + ": " + tail
	if e.Basis == RouteBasisStatic && e.Uncertain {
		summary += fmt.Sprintf(" (没观察到实际连接, 按规则表推断; 前面有 %d 条规则集 / GEOIP 等规则无法在这里判断, 结果可能不准)", e.UndecidedRules)
	}
	return code, summary
}

// routePath is "命中规则 #12 DOMAIN-SUFFIX,google.com → 节点选择 → 自动 → 香港01".
func routePath(e RouteExplanation) string {
	parts := []string{}
	switch {
	case e.Mode == ModeGlobal:
		parts = append(parts, "全局模式 (不看规则)")
	case e.Rule != nil && e.Rule.Index > 0:
		parts = append(parts, fmt.Sprintf("命中规则 #%d %s", e.Rule.Index, routeRuleText(*e.Rule)))
	case e.Rule != nil:
		parts = append(parts, "命中规则 "+routeRuleText(*e.Rule))
	default:
		parts = append(parts, "没有命中任何规则")
	}
	for _, hop := range e.Chain {
		parts = append(parts, hop.Name)
	}
	if e.Exit != "" && (len(e.Chain) == 0 || e.Chain[len(e.Chain)-1].Name != e.Exit) {
		parts = append(parts, e.Exit)
	}
	return strings.Join(parts, " → ")
}

func routeRuleText(rule RouteRule) string {
	if rule.Payload == "" {
		return rule.Type
	}
	return rule.Type + "," + rule.Payload
}

// switchHint names the group to switch in: the last select group on the way.
func switchHint(chain []RouteHop) string {
	for index := len(chain) - 1; index >= 0; index-- {
		if strings.EqualFold(chain[index].Type, "select") {
			return "换节点: 在组「" + chain[index].Name + "」里选别的成员"
		}
	}
	if len(chain) > 0 {
		return "组「" + chain[len(chain)-1].Name + "」是自动选择的, 等它重测或手动测速"
	}
	return "换一个出口"
}

package clientprofile

import (
	"bufio"
	"context"
	"errors"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"
)

// explainFixture: rules → 节点选择 (select) → 自动 (url-test) → hk01.
func explainFixture(t *testing.T) (*Service, *fakeDataplane) {
	t.Helper()
	service, dataplane, _ := newTestService(t)
	dataplane.rules = []Rule{
		{Type: "ProcessName", Payload: "hx-pxyd", Proxy: "DIRECT", Source: "client"},
		{Type: "DomainSuffix", Payload: "example.com", Proxy: "节点选择", Source: "profile"},
		{Type: "Domain", Payload: "blocked.example.org", Proxy: "REJECT", Source: "profile"},
		{Type: "RuleSet", Payload: "proxy-list", Proxy: "节点选择", Source: "profile"},
		{Type: "Match", Payload: "", Proxy: "DIRECT", Source: "profile"},
	}
	dataplane.groups = []Group{
		{Name: "节点选择", Type: "select", Now: "自动", All: []GroupMember{{Name: "自动", Alive: true}, {Name: "jp03", Alive: true}}},
		{Name: "自动", Type: "url-test", Now: "hk01", All: []GroupMember{
			{Name: "hk01", Type: "vless", Delay: 120, Alive: true}, {Name: "jp03", Type: "trojan", Alive: false}}},
		{Name: "GLOBAL", Type: "select", Now: "jp03", All: []GroupMember{{Name: "jp03"}}},
	}
	dataplane.dnsAnswers = []string{"198.18.0.7"}
	return service, dataplane
}

func TestExplainRouteWalksRuleThroughGroupsToTheNode(t *testing.T) {
	service, dataplane := explainFixture(t)
	dataplane.proxyDelays = map[string]int{"hk01": 182}

	got, err := service.ExplainRoute(context.Background(), ExplainRequest{Host: "https://www.example.com/path"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Host != "www.example.com" || got.Port != 443 || got.Basis != RouteBasisStatic || got.Uncertain {
		t.Fatalf("explanation = %+v", got)
	}
	if got.Rule == nil || got.Rule.Index != 2 || got.Rule.Payload != "example.com" {
		t.Fatalf("rule = %+v (the process rule is skipped as caller-specific)", got.Rule)
	}
	if len(got.Chain) != 2 || got.Chain[0].Name != "节点选择" || got.Chain[1].Name != "自动" || got.Chain[1].Alive != 1 || got.Chain[1].Members != 2 {
		t.Fatalf("chain = %+v", got.Chain)
	}
	if got.Exit != "hk01" || got.Node == nil || !got.Node.Alive || got.Node.DelayMs != 182 || got.Node.CachedDelayMs != 120 || got.Node.Type != "vless" {
		t.Fatalf("exit %q node %+v", got.Exit, got.Node)
	}
	if !got.DNS.FakeIP || got.Verdict != RouteOK {
		t.Fatalf("dns %+v verdict %q", got.DNS, got.Verdict)
	}
	for _, part := range []string{"#2", "节点选择 → 自动 → hk01", "182 ms"} {
		if !strings.Contains(got.Summary, part) {
			t.Fatalf("summary %q lacks %q", got.Summary, part)
		}
	}
}

func TestExplainRouteSaysTheNodeIsDead(t *testing.T) {
	service, dataplane := explainFixture(t)
	dataplane.proxyDelays = map[string]int{"hk01": 0}

	got, err := service.ExplainRoute(context.Background(), ExplainRequest{Host: "api.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Verdict != RouteNodeDown || got.Node == nil || got.Node.Alive {
		t.Fatalf("verdict %q node %+v", got.Verdict, got.Node)
	}
	for _, part := range []string{"hk01", "测不通", "「节点选择」"} {
		if !strings.Contains(got.Summary, part) {
			t.Fatalf("summary %q lacks %q", got.Summary, part)
		}
	}
}

func TestExplainRoutePrefersTheLiveConnection(t *testing.T) {
	service, dataplane := explainFixture(t)
	dataplane.connections = []Connection{
		{ID: "old", Host: "video.example.net", Rule: "RuleSet", RulePayload: "proxy-list", Chains: []string{"hk01", "自动", "节点选择"}, Start: time.Now().Add(-time.Minute)},
		{ID: "new", Host: "video.example.net", Rule: "RuleSet", RulePayload: "proxy-list", Chains: []string{"jp03", "节点选择"}, Start: time.Now()},
		{ID: "probe", Host: "video.example.net", Inbound: ProbeGroup, Rule: "Match", Chains: []string{"hk01", ProbeGroup}, Start: time.Now().Add(time.Minute)},
	}
	got, err := service.ExplainRoute(context.Background(), ExplainRequest{Host: "video.example.net"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Basis != RouteBasisConnection || got.Exit != "jp03" || got.Rule == nil || got.Rule.Index != 4 {
		t.Fatalf("explanation = %+v rule %+v", got, got.Rule)
	}
	if len(got.Chain) != 1 || got.Chain[0].Name != "节点选择" {
		t.Fatalf("chain = %+v", got.Chain)
	}
	if len(got.Notes) == 0 || !strings.Contains(got.Notes[0], "自动") && !strings.Contains(got.Notes[0], "hk01") {
		t.Fatalf("the selection now points elsewhere, notes = %v", got.Notes)
	}
}

func TestExplainRouteStaticMatchIsMarkedUncertainBehindRuleSets(t *testing.T) {
	service, _ := explainFixture(t)
	got, err := service.ExplainRoute(context.Background(), ExplainRequest{Host: "news.example.net", NoProbe: true})
	if err != nil {
		t.Fatal(err)
	}
	if got.Rule == nil || got.Rule.Index != 5 || !got.Uncertain || got.UndecidedRules != 1 || got.Verdict != RouteDirect {
		t.Fatalf("explanation = %+v rule %+v", got, got.Rule)
	}
	if !strings.Contains(got.Summary, "可能不准") || got.Node != nil {
		t.Fatalf("summary %q node %+v", got.Summary, got.Node)
	}
}

func TestExplainRouteModesAndReject(t *testing.T) {
	service, _ := explainFixture(t)
	ctx := context.Background()
	got, err := service.ExplainRoute(ctx, ExplainRequest{Host: "blocked.example.org"})
	if err != nil || got.Verdict != RouteRejected || got.Exit != "REJECT" {
		t.Fatalf("reject = %+v, %v", got, err)
	}
	if err := service.SetMode(ctx, ModeGlobal, nil); err != nil {
		t.Fatal(err)
	}
	got, err = service.ExplainRoute(ctx, ExplainRequest{Host: "www.example.com"})
	if err != nil || got.Basis != RouteBasisMode || got.Rule != nil || got.Exit != "jp03" || !strings.Contains(got.Summary, "全局模式") {
		t.Fatalf("global = %+v, %v", got, err)
	}
	if err := service.SetMode(ctx, ModeDirect, nil); err != nil {
		t.Fatal(err)
	}
	got, err = service.ExplainRoute(ctx, ExplainRequest{Host: "www.example.com"})
	if err != nil || got.Verdict != RouteDirect || got.Exit != "DIRECT" || got.Node != nil {
		t.Fatalf("direct = %+v, %v", got, err)
	}
}

func TestExplainRouteProbesThroughTheDiagnosisListener(t *testing.T) {
	service, dataplane := explainFixture(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	requests := make(chan string, 1)
	go func() { // ends when the listener closes
		for {
			connection, err := listener.Accept()
			if err != nil {
				return
			}
			line, _ := bufio.NewReader(connection).ReadString('\n')
			requests <- line
			// the data plane matched and dialled: the connection shows up by its source
			dataplane.mu.Lock()
			dataplane.connections = []Connection{{ID: "p", Host: "shop.example.net", Inbound: DiagnoseListener,
				Source: connection.RemoteAddr().String(), Rule: "RuleSet", RulePayload: "proxy-list", Chains: []string{"jp03", "节点选择"}}}
			dataplane.mu.Unlock()
			_, _ = connection.Write([]byte("HTTP/1.1 200 Connection established\r\n\r\n"))
			defer connection.Close()
		}
	}()
	_, portText, _ := net.SplitHostPort(listener.Addr().String())
	port, _ := strconv.Atoi(portText)
	if err := service.updateSettings(context.Background(), nil, func(settings *Settings) error {
		settings.Ports.Diagnose = port
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	got, err := service.ExplainRoute(context.Background(), ExplainRequest{Host: "shop.example.net:8443"})
	if err != nil {
		t.Fatal(err)
	}
	if line := <-requests; !strings.HasPrefix(line, "CONNECT shop.example.net:8443 ") {
		t.Fatalf("probe sent %q", line)
	}
	if got.Basis != RouteBasisProbe || got.Exit != "jp03" || got.Rule == nil || got.Rule.Index != 4 || got.Uncertain {
		t.Fatalf("explanation = %+v rule %+v", got, got.Rule)
	}
}

func TestExplainTargetAndRuleMatching(t *testing.T) {
	for _, bad := range []string{"", "ftp://example.com", "https://"} {
		if _, _, err := explainTarget(bad); !errors.Is(err, ErrInvalid) {
			t.Fatalf("explainTarget(%q) err = %v", bad, err)
		}
	}
	if host, port, err := explainTarget("http://WWW.Example.COM.:8080/x"); err != nil || host != "www.example.com" || port != 8080 {
		t.Fatalf("got %q %d %v", host, port, err)
	}
	cases := []struct {
		rule Rule
		host string
		port int
		want ruleDecision
	}{
		{Rule{Type: "DOMAIN-SUFFIX", Payload: "example.com"}, "example.com", 443, ruleMatch},
		{Rule{Type: "DomainSuffix", Payload: "example.com"}, "badexample.com", 443, ruleNoMatch},
		{Rule{Type: "DomainKeyword", Payload: "exam"}, "www.example.com", 443, ruleMatch},
		{Rule{Type: "DomainRegex", Payload: `^api\.`}, "api.example.com", 443, ruleMatch},
		{Rule{Type: "IPCIDR", Payload: "203.0.113.0/24"}, "203.0.113.9", 443, ruleMatch},
		{Rule{Type: "IPCIDR", Payload: "203.0.113.0/24"}, "example.com", 443, ruleUndecided},
		{Rule{Type: "DstPort", Payload: "80/8000-9000"}, "example.com", 8443, ruleMatch},
		{Rule{Type: "DstPort", Payload: "80"}, "example.com", 443, ruleNoMatch},
		{Rule{Type: "GeoSite", Payload: "google"}, "example.com", 443, ruleUndecided},
		{Rule{Type: "ProcessName", Payload: "curl"}, "example.com", 443, ruleCaller},
	}
	for _, c := range cases {
		if got := matchRule(c.rule, c.host, c.port); got != c.want {
			t.Fatalf("matchRule(%+v, %s:%d) = %v, want %v", c.rule, c.host, c.port, got, c.want)
		}
	}
	// a selection cycle ends the walk instead of looping
	hops, exit := walkChain(map[string]Group{"a": {Name: "a", Now: "b"}, "b": {Name: "b", Now: "a"}}, "a")
	if len(hops) != 2 || exit != "" {
		t.Fatalf("cycle: hops %+v exit %q", hops, exit)
	}
}

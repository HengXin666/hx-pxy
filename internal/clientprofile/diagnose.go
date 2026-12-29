package clientprofile

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The diagnosis (POST /diagnose, CLIENT_API §3.7): one URL is measured stage
// by stage, so a slow page can be pinned on DNS, on hx-pxy itself (the local
// listener and the Mihomo controller), on the node, or on the target. The
// verdict over the measurements is a pure function (diagnose_verdict.go).

// DiagnoseListener is the hidden loopback mixed listener the diagnosis
// request enters by. Unlike the probe listener it has no `proxy`, so its
// traffic goes through the user's rules like any program's; the compiler
// exempts it from the PROCESS-NAME rule that sends the control plane's own
// dials DIRECT (CLIENT_API §5).
const DiagnoseListener = "hx-diag"

// ErrDiagnoseBusy is a second diagnosis while one is running.
var ErrDiagnoseBusy = errors.New("diagnose_busy")

// Stage names of DiagnoseResult.Stages, in the order they run.
const (
	StageController = "controller" // one controller round trip; detail carries version, connections, apply state
	StageDNS        = "dns"        // the data plane's resolver for the host
	StageLocal      = "local"      // TCP connect to the client mixed port
	StageConnect    = "connect"    // CONNECT answered by the local listener (https only)
	StageTLS        = "tls"        // TLS through the tunnel: rule, dial to the node, node to target, handshake
	StageFirstByte  = "first_byte" // request sent to first response byte
	StageRequest    = "request"    // the whole GET, up to 64 KiB of body
	StageNode204    = "node_204"   // the node's URL test against generate_204
	StageNodeTarget = "node_target"
	StageDirect     = "direct" // DIRECT's URL test against the target
)

const (
	defaultDiagnoseURL    = "https://www.google.com"
	diagnoseTimeout       = 20 * time.Second
	diagnoseRequestBudget = 8 * time.Second
	diagnoseDelayBudget   = 5 * time.Second
	diagnoseBodyLimit     = 64 << 10
	diagnoseGeneric204    = defaultDelayURL
)

// DiagnoseRequest is the body of POST /diagnose; an empty URL is
// https://www.google.com.
type DiagnoseRequest struct {
	URL string `json:"url"`
}

// Stage is one measured step. Ms is 0 when the step did not run or failed;
// Skipped marks a step that does not apply (an IP host needs no DNS).
type Stage struct {
	Name    string `json:"name"`
	Ms      int    `json:"ms"`
	OK      bool   `json:"ok"`
	Skipped bool   `json:"skipped,omitempty"`
	Detail  string `json:"detail"`
}

// DiagnoseResult is the answer of POST /diagnose. Chains is Mihomo's order
// (chains[0] is the final exit, Node); Rule and Chains are empty when the
// request never reached the data plane's connection table.
type DiagnoseResult struct {
	URL         string   `json:"url"`
	Host        string   `json:"host"`
	Stages      []Stage  `json:"stages"`
	Status      int      `json:"status"`
	Rule        string   `json:"rule"`
	RulePayload string   `json:"rulePayload"`
	Chains      []string `json:"chains"`
	Node        string   `json:"node"`
	Verdict     string   `json:"verdict"`
	Summary     string   `json:"summary"`
	// Role says in plain words which role the daemon runs in (role.go): in
	// the service role the desktop's own traffic is not hx-pxy's.
	Role string `json:"role"`
}

// Diagnose measures one URL stage by stage. Only one runs at a time.
/*
切换节点后断开旧连接; 分阶段诊断慢在哪一段
.agents/notes/implemented/feature/2026-12-20-client-diagnose.md
*/
func (s *Service) Diagnose(ctx context.Context, request DiagnoseRequest) (DiagnoseResult, error) {
	if err := s.requireDataplane(); err != nil {
		return DiagnoseResult{}, err
	}
	target, host, err := diagnoseTarget(request.URL)
	if err != nil {
		return DiagnoseResult{}, err
	}
	if !s.diagMu.TryLock() {
		return DiagnoseResult{}, ErrDiagnoseBusy
	}
	defer s.diagMu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, diagnoseTimeout)
	defer cancel()
	settings, err := s.Settings(ctx)
	if err != nil {
		return DiagnoseResult{}, err
	}
	result := DiagnoseResult{URL: target, Host: host, Stages: []Stage{}, Chains: []string{}}
	if settings.desktop() {
		result.Role = roleSummary(RoleDesktop)
	} else {
		result.Role = roleSummary(RoleService)
	}
	var facts diagnoseFacts
	// Opened first: the stages before the request give the subscription
	// time to be in place when the request's lines are written.
	connectionLog := s.startConnectionLog(ctx)

	controller := s.diagnoseController(ctx)
	facts.ControllerOK, facts.ControllerMs = controller.OK, controller.Ms
	result.Stages = append(result.Stages, controller)

	dns := s.diagnoseDNS(ctx, host)
	facts.DNSOK, facts.DNSMs, facts.DNSSkipped = dns.OK, dns.Ms, dns.Skipped
	result.Stages = append(result.Stages, dns)

	local := diagnoseLocal(ctx, s.servedMixedPort(settings))
	facts.LocalOK, facts.LocalMs, facts.LocalSkipped = local.OK, local.Ms, local.Skipped
	result.Stages = append(result.Stages, local)

	var connections int
	address, err := s.diagnoseAddress(ctx)
	if err != nil {
		connectionLog.stop(ctx, 0)
		result.Stages = append(result.Stages, Stage{Name: StageRequest, Detail: "诊断入口不可用: " + probeErrorText(err)})
	} else {
		trace := proxiedGet(ctx, address, target, func(source string) {
			snapshot, err := s.dataplane.Connections(ctx)
			if err != nil {
				return
			}
			connections = len(snapshot.Items)
			if found, ok := findDiagnoseConnection(snapshot.Items, source, host); ok {
				result.Rule, result.RulePayload = found.Rule, found.RulePayload
				result.Chains = append([]string{}, found.Chains...)
			}
		})
		result.Status = trace.status
		result.Stages = append(result.Stages, trace.stages(strings.EqualFold(scheme(target), "https"))...)
		facts.RequestOK, facts.ConnectMs, facts.TTFBMs = trace.err == nil, millis(trace.connect), millis(trace.ttfb)
		facts.DialError = mergeConnectionLog(&result, connectionLog.stop(ctx, diagnoseLogGrace), trace.source)
	}
	if len(result.Chains) > 0 {
		result.Node = result.Chains[0]
	}
	facts.Exit = result.Node
	if connections > 0 {
		result.Stages[0].Detail += fmt.Sprintf(" · %d 条连接", connections)
	}

	for _, stage := range s.diagnoseDelays(ctx, target, result.Node) {
		switch stage.Name {
		case StageNode204:
			facts.NodeTested, facts.Node204Ms = !stage.Skipped, stage.Ms
		case StageNodeTarget:
			facts.NodeTargetMs = stage.Ms
		case StageDirect:
			facts.DirectTested, facts.DirectMs = !stage.Skipped, stage.Ms
		}
		result.Stages = append(result.Stages, stage)
	}
	result.Verdict, result.Summary = diagnoseVerdict(facts)
	return result, nil
}

func diagnoseTarget(raw string) (string, string, error) {
	target := strings.TrimSpace(raw)
	if target == "" {
		target = defaultDiagnoseURL
	}
	if !strings.Contains(target, "://") {
		target = "https://" + target
	}
	parsed, err := url.Parse(target)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" {
		return "", "", fmt.Errorf("%w: url must be http or https", ErrInvalid)
	}
	return parsed.String(), parsed.Hostname(), nil
}

func scheme(target string) string {
	if index := strings.Index(target, "://"); index > 0 {
		return target[:index]
	}
	return ""
}

func (s *Service) diagnoseController(ctx context.Context) Stage {
	stage := Stage{Name: StageController}
	callContext, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	started := time.Now()
	version, err := s.dataplane.ControllerPing(callContext)
	if err != nil {
		stage.Detail = "Mihomo 控制器无应答: " + probeErrorText(err)
		return stage
	}
	stage.OK, stage.Ms = true, millis(time.Since(started))
	stage.Detail = "Mihomo " + version
	// A held service lock is a profile write or an apply in progress.
	if s.mu.TryLock() {
		s.mu.Unlock()
	} else {
		stage.Detail += " · 正在应用配置"
	}
	return stage
}

func (s *Service) diagnoseDNS(ctx context.Context, host string) Stage {
	stage := Stage{Name: StageDNS}
	if _, err := netip.ParseAddr(host); err == nil {
		stage.OK, stage.Skipped, stage.Detail = true, true, "IP 地址, 不用解析"
		return stage
	}
	callContext, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	started := time.Now()
	answers, err := s.dataplane.DNSQuery(callContext, host)
	elapsed := time.Since(started)
	if err != nil {
		stage.Ms, stage.Detail = millis(elapsed), "解析失败: "+probeErrorText(err)
		return stage
	}
	stage.Ms = millis(elapsed)
	if len(answers) == 0 {
		stage.Detail = "没有 A / AAAA 记录"
		return stage
	}
	stage.OK = true
	shown := answers
	if len(shown) > 4 {
		shown = shown[:4]
	}
	stage.Detail = strings.Join(shown, ", ")
	if len(answers) > len(shown) {
		stage.Detail += fmt.Sprintf(" 等 %d 个", len(answers))
	}
	if anyFakeIP(answers) {
		stage.Detail += " (fake-ip)"
	}
	return stage
}

// fakeIPRange is Mihomo's default fake-ip pool.
var fakeIPRange = netip.MustParsePrefix("198.18.0.0/15")

func anyFakeIP(answers []string) bool {
	for _, answer := range answers {
		if addr, err := netip.ParseAddr(answer); err == nil && fakeIPRange.Contains(addr) {
			return true
		}
	}
	return false
}

// diagnoseLocal times a TCP connect to the client mixed port: how fast the
// local data plane accepts, with nothing remote involved.
func diagnoseLocal(ctx context.Context, port int) Stage {
	stage := Stage{Name: StageLocal}
	if port <= 0 {
		stage.OK, stage.Skipped, stage.Detail = true, true, "混合端口未开启"
		return stage
	}
	address := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	started := time.Now()
	connection, err := (&net.Dialer{Timeout: time.Second}).DialContext(ctx, "tcp", address)
	if err != nil {
		stage.Detail = address + " 连不上: " + probeErrorText(err)
		return stage
	}
	stage.OK, stage.Ms, stage.Detail = true, millis(time.Since(started)), address
	_ = connection.Close()
	return stage
}

// diagnoseAddress returns the diagnosis listener, allocating a free loopback
// port and applying it the first time (like probeAddress).
func (s *Service) diagnoseAddress(ctx context.Context) (string, error) {
	settings, err := s.Settings(ctx)
	if err != nil {
		return "", err
	}
	port := settings.Ports.Diagnose
	if port == 0 {
		if port, err = freeLoopbackPort(); err != nil {
			return "", err
		}
		chosen := port
		if err := s.updateSettings(ctx, nil, func(next *Settings) error {
			next.Ports.Diagnose = chosen
			return nil
		}); err != nil {
			return "", fmt.Errorf("enable the diagnosis listener: %w", err)
		}
	}
	address := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	if err := waitLoopback(ctx, address, "the diagnosis listener"); err != nil {
		return "", err
	}
	return address, nil
}

// findDiagnoseConnection picks the diagnosis request out of the connection
// table: the one whose source is the local end of our dial, else the newest
// one to the host that entered by the diagnosis listener.
func findDiagnoseConnection(items []Connection, source, host string) (Connection, bool) {
	if source != "" {
		for _, item := range items {
			if item.Source == source {
				return item, true
			}
		}
	}
	var best Connection
	found := false
	for _, item := range items {
		if item.Inbound != DiagnoseListener || !strings.EqualFold(item.Host, host) {
			continue
		}
		if !found || item.Start.After(best.Start) {
			best, found = item, true
		}
	}
	return best, found
}

// diagnoseDelays runs the data plane's URL tests at once: the exit node
// against generate_204 and the target, and DIRECT against the target. A
// DIRECT or REJECT exit has no node to test.
func (s *Service) diagnoseDelays(ctx context.Context, target, node string) []Stage {
	budget := diagnoseDelayBudget
	if deadline, ok := ctx.Deadline(); ok {
		if left := time.Until(deadline) - 300*time.Millisecond; left < budget {
			budget = left
		}
	}
	type job struct {
		stage       string
		proxy, link string
	}
	jobs := []job{{StageDirect, "DIRECT", target}}
	proxied := node != "" && !isBuiltinExit(node)
	if proxied {
		jobs = []job{{StageNode204, node, diagnoseGeneric204}, {StageNodeTarget, node, target}, {StageDirect, "DIRECT", target}}
	}
	stages := make([]Stage, len(jobs))
	if budget < 500*time.Millisecond {
		for index, item := range jobs {
			stages[index] = Stage{Name: item.stage, Skipped: true, Detail: "超出诊断时限, 未测"}
		}
		return withSkippedNode(stages, proxied, node)
	}
	var wait sync.WaitGroup
	for index, item := range jobs {
		wait.Add(1)
		go func() { // at most three, all done before return
			defer wait.Done()
			delay, err := s.dataplane.ProxyDelay(ctx, item.proxy, item.link, budget)
			stage := Stage{Name: item.stage, Ms: delay, OK: err == nil && delay > 0, Detail: item.proxy + " → " + item.link}
			if !stage.OK {
				stage.Ms, stage.Detail = 0, item.proxy+" → "+item.link+": 超时或失败"
			}
			stages[index] = stage
		}()
	}
	wait.Wait()
	return withSkippedNode(stages, proxied, node)
}

// withSkippedNode puts skipped node stages in front when the exit is no node.
func withSkippedNode(stages []Stage, proxied bool, node string) []Stage {
	if proxied {
		return stages
	}
	reason := "出口不是节点 (" + node + ")"
	if node == "" {
		reason = "没有找到这条连接的出口"
	}
	return append([]Stage{
		{Name: StageNode204, Skipped: true, Detail: reason},
		{Name: StageNodeTarget, Skipped: true, Detail: reason},
	}, stages...)
}

// isBuiltinExit is DIRECT, REJECT and the other policies Mihomo defines.
func isBuiltinExit(name string) bool {
	upper := strings.ToUpper(name)
	return upper == "DIRECT" || strings.HasPrefix(upper, "REJECT") || upper == "PASS" || upper == "COMPATIBLE"
}

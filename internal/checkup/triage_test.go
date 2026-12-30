package checkup

import (
	"context"
	"strings"
	"testing"
	"time"
)

// TestTriageScenarios is the fault table of #190: each common fault, one
// sentence on the first red (or amber) link, and one button for it (a
// daemon or client action, or a command to copy).
func TestTriageScenarios(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	expired := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		name   string
		change func(*Facts)
		first  string
		status string
		cause  string
		action string
		manual string
	}{
		{name: "gsettings proxy at a dead port", change: func(f *Facts) {
			f.ProxyBackends = Probe[[]ProxyBackendFact]{Ran: true, Value: []ProxyBackendFact{
				{Name: "gsettings", Label: "GSettings 系统代理", Mode: "manual", Host: "127.0.0.1", Port: 2334}}}
		}, first: CheckSystemProxy, status: StatusFail, cause: "127.0.0.1:2334", action: ActionOpenEnvFix},
		{name: "gitconfig proxy at a dead port", change: func(f *Facts) {
			f.ProxyBackends = Probe[[]ProxyBackendFact]{Ran: true, Value: []ProxyBackendFact{
				{Name: "gitconfig", Reader: "git", Label: "~/.gitconfig 的 http.https://github.com.proxy", Mode: "manual", Host: "127.0.0.1", Port: 2334,
					Manual: "git config --global --unset http.https://github.com.proxy"}}}
		}, first: CheckSystemProxy, status: StatusFail, cause: "git 拉 GitHub 会失败", action: ActionOpenEnvFix, manual: "git config --global --unset"},
		{name: "a live gitconfig proxy elsewhere is fine", change: func(f *Facts) {
			f.ProxyBackends = Probe[[]ProxyBackendFact]{Ran: true, Value: []ProxyBackendFact{
				{Name: "gitconfig", Reader: "git", Label: "~/.gitconfig", Mode: "manual", Host: "127.0.0.1", Port: 7890, Listening: true}}}
		}},
		{name: "clash verge holds the ports", change: func(f *Facts) {
			f.Client.Value.Verge.Processes = []string{"verge-mihomo"}
		}, first: CheckConflicts, status: StatusFail, cause: "Clash Verge 还在运行", manual: "clash-verge-service"},
		{name: "global mode by accident", change: func(f *Facts) { f.Client.Value.Mode = "global" },
			first: CheckMode, status: StatusWarn, cause: "全局模式", action: ActionRuleMode},
		{name: "every node times out", change: func(f *Facts) {
			f.Exit.Value.Ms, f.Exit.Value.Group, f.Exit.Value.Sampled = 0, "节点选择", 8
		}, first: CheckProxy, status: StatusFail, cause: "节点全部超时", action: ActionRefreshSources},
		{name: "this node is down, another is up", change: func(f *Facts) {
			exit := &f.Exit.Value
			exit.Ms, exit.Group, exit.Sampled, exit.Alive, exit.Best, exit.BestMs = 0, "节点选择", 8, 3, "日本01", 90
		}, first: CheckProxy, status: StatusFail, cause: "同组还有能用的", action: ActionBestNode},
		{name: "traffic used up by userinfo", change: func(f *Facts) {
			f.Client.Value.Profiles[0].Usage = &SourceUsage{Used: 100 << 30, Total: 100 << 30}
		}, first: CheckSubscriptions, status: StatusFail, cause: "流量用完", action: ActionRefreshSources},
		{name: "expired by userinfo", change: func(f *Facts) {
			f.Client.Value.Profiles[0].Usage = &SourceUsage{Total: 100 << 30, Expire: &expired}
		}, first: CheckSubscriptions, status: StatusFail, cause: "已过期 (2026-12-01)", action: ActionRefreshSources},
		{name: "traffic used up by info node", change: func(f *Facts) {
			f.InfoNodes = Probe[[]string]{Ran: true, Value: []string{"剩余流量：0.00 GB"}}
		}, first: CheckSubscriptions, status: StatusFail, cause: "流量用完", action: ActionRefreshSources},
		{name: "expired by info node", change: func(f *Facts) {
			f.InfoNodes = Probe[[]string]{Ran: true, Value: []string{"剩余流量：12.5 GB", "套餐到期：2026-12-01"}}
		}, first: CheckSubscriptions, status: StatusFail, cause: "已过期", action: ActionRefreshSources},
		{name: "fake-ip nameserver left in resolv.conf", change: func(f *Facts) {
			f.Client.Value.TUN = TUNFact{}
			f.Nameservers = Probe[[]string]{Ran: true, Value: []string{"198.18.0.2"}}
			f.DNS = Probe[DNSFact]{Ran: true, Err: "no such host", Value: DNSFact{Host: "www.google.com"}}
		}, first: CheckDNS, status: StatusFail, cause: "假 DNS 198.18.0.2", action: ActionOpenEnvFix, manual: "/etc/resolv.conf"},
		{name: "fake-ip nameserver while a TUN answers is fine", change: func(f *Facts) {
			f.Nameservers = Probe[[]string]{Ran: true, Value: []string{"198.18.0.2"}}
		}},
		{name: "clock two minutes slow", change: func(f *Facts) {
			f.ClockSkew = Probe[time.Duration]{Ran: true, Value: -125 * time.Second}
		}, first: CheckClock, status: StatusFail, cause: "慢了 125 秒", manual: "timedatectl set-ntp"},
		{name: "clock 40 s fast warns", change: func(f *Facts) {
			f.ClockSkew = Probe[time.Duration]{Ran: true, Value: 40 * time.Second}
		}, first: CheckClock, status: StatusWarn, cause: "快了 40 秒", manual: "timedatectl"},
		{name: "hxoad enabled but not running", change: func(f *Facts) {
			f.RemoteUnits = Probe[[]string]{Ran: true, Value: []string{"hxoad.service"}}
		}, first: CheckRemote, status: StatusFail, cause: "hxoad.service 没在运行", manual: "systemctl --user restart hxoad.service"},
		{name: "hxoad enabled and running", change: func(f *Facts) {
			f.RemoteUnits = Probe[[]string]{Ran: true, Value: []string{"hxoad.service"}}
			f.Processes.Value = append(f.Processes.Value, Process{PID: 7, Comm: "hxoad"})
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			facts := healthy()
			facts.Now = now
			test.change(&facts)
			report := Evaluate(facts)
			if test.first == "" {
				if report.Verdict != "ok" {
					t.Fatalf("verdict %s (%s), want ok", report.Verdict, report.Summary)
				}
				return
			}
			if report.First != test.first {
				t.Fatalf("first = %s (%s), want %s", report.First, report.Summary, test.first)
			}
			check := findCheck(report, test.first)
			if check.Status != test.status || !strings.Contains(check.Cause, test.cause) {
				t.Fatalf("%s = %s %q, want %s with %q", check.ID, check.Status, check.Cause, test.status, test.cause)
			}
			if check.Action != test.action || !strings.Contains(check.Manual, test.manual) {
				t.Fatalf("button action %q manual %q, want %q %q", check.Action, check.Manual, test.action, test.manual)
			}
			if check.Action == "" && check.Manual == "" {
				t.Fatalf("%s has no button", check.ID)
			}
		})
	}
}

func findCheck(report Report, id string) Check {
	for _, check := range report.Checks {
		if check.ID == id {
			return check
		}
	}
	return Check{}
}

func TestPlanNames(t *testing.T) {
	for name, want := range map[string]float64{"剩余流量：0 GB": 0, "剩余流量: 512 MB": 0.5, "Traffic: 1.5T": 1536, "流量剩余：12.50GB": 12.5} {
		if got, ok := remainingTraffic(name); !ok || got != want {
			t.Errorf("remainingTraffic(%q) = %v %v, want %v", name, got, ok, want)
		}
	}
	if _, ok := remainingTraffic("🇭🇰 香港 01"); ok {
		t.Error("a server name read as traffic")
	}
	got, ok := expiryDate("套餐到期：2026-12-01")
	if !ok || got.UTC().Format(time.RFC3339) != "2026-12-01T16:00:00Z" {
		t.Errorf("expiryDate = %v %v", got, ok)
	}
	if !IsInfoNode("过期时间: 2027/01/02") || IsInfoNode("JP 01") {
		t.Error("IsInfoNode")
	}
}

func TestExitSampling(t *testing.T) {
	client := &fakeClient{exit: "香港01", delays: map[string]int{"DIRECT": 30}}
	report, err := newTestService(client).Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if proxy := findCheck(report, CheckProxy); !strings.Contains(proxy.Cause, "节点全部超时") || !strings.Contains(proxy.Detail, "另测 1 个") {
		t.Fatalf("all dead: %+v", proxy)
	}
	client.delays["日本01"] = 95
	report, _ = newTestService(client).Run(context.Background())
	if proxy := findCheck(report, CheckProxy); proxy.Action != ActionBestNode || !strings.Contains(proxy.Detail, "日本01 95 ms") {
		t.Fatalf("one alive: %+v", proxy)
	}
}

func TestParseNameservers(t *testing.T) {
	got := ParseNameservers(strings.NewReader("# x\nnameserver 198.18.0.2\nsearch lan\nnameserver ::1\n"))
	if strings.Join(got, ",") != "198.18.0.2,::1" {
		t.Fatalf("got %v", got)
	}
}

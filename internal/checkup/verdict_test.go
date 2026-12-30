package checkup

import (
	"strings"
	"testing"
)

// healthy is a client daemon where every layer answers well.
func healthy() Facts {
	return Facts{
		Daemon:    DaemonFacts{Version: "0.3.19", Profile: "client"},
		Dataplane: DataplaneFacts{Available: true, Running: true, State: "running", PID: 42, Version: "v1.19"},
		Client: Probe[ClientFacts]{Ran: true, Value: ClientFacts{
			MixedPort:   7897,
			SystemProxy: SystemProxyFact{Enabled: true, Applied: true, Desktop: "kde"},
			TUN:         TUNFact{Enabled: true, Available: true, Active: true},
			Profiles:    []SourceFact{{Kind: "profile", Name: "机场", Enabled: true, Active: true}},
		}},
		Subscriptions: Probe[[]SourceFact]{Ran: true},
		Processes:     Probe[[]Process]{Ran: true, Value: []Process{{PID: 42, Comm: "mihomo"}}},
		RouteDevice:   Probe[string]{Ran: true, Value: ManagedTUNDevice},
		DNS:           Probe[DNSFact]{Ran: true, Value: DNSFact{Host: "www.google.com", Addrs: []string{"198.18.0.7"}, FakeIP: true, Ms: 3}},
		Direct:        Probe[int]{Ran: true, Value: 80},
		Exit:          Probe[ExitFact]{Ran: true, Value: ExitFact{Host: "www.google.com", Rule: "MATCH", Chain: []string{"节点选择"}, Exit: "香港01", Ms: 120}},
	}
}

func statuses(report Report) map[string]string {
	out := map[string]string{}
	for _, check := range report.Checks {
		out[check.ID] = check.Status
	}
	return out
}

func TestEvaluateChain(t *testing.T) {
	tests := []struct {
		name    string
		change  func(*Facts)
		verdict string
		first   string
		want    map[string]string
		cause   string
	}{
		{name: "healthy", change: func(*Facts) {}, verdict: "ok",
			want: map[string]string{CheckDaemon: StatusPass, CheckProxy: StatusPass, CheckRemote: StatusSkip}},
		{name: "mihomo down skips what stands on it", change: func(f *Facts) {
			f.Dataplane.Running, f.Dataplane.State, f.Dataplane.LastError = false, "failed", "exit status 1"
		}, verdict: "fail", first: CheckMihomo, cause: "Mihomo 没在运行",
			want: map[string]string{CheckConfig: StatusSkip, CheckDirect: StatusSkip, CheckProxy: StatusSkip, CheckTUN: StatusSkip,
				CheckSubscriptions: StatusPass, CheckDNS: StatusPass}},
		{name: "subscription 403 withholds listeners", change: func(f *Facts) {
			f.Subscriptions.Value = []SourceFact{{Kind: "server", Name: "主力", Enabled: true, FailureCode: "http_403", ConsecutiveFailures: 3}}
			f.Dataplane.Withheld = map[string]int{"pinned_node_unavailable": 41}
		}, verdict: "fail", first: CheckSubscriptions, cause: "订阅刷新失败",
			want: map[string]string{CheckProxy: StatusPass}},
		{name: "retired pins with healthy subscriptions are a warning to repin", change: func(f *Facts) {
			f.Dataplane.Withheld = map[string]int{"pinned_node_unavailable": 37}
			f.Pins = Probe[[]PinFact]{Ran: true, Value: []PinFact{
				{Listener: "pq7965", Node: "https 129.153.93.183", Replacement: "美国LisaMNZ-rl"},
				{Listener: "harklane-04", Node: "🇯🇵 日本 63"},
			}}
		}, verdict: "warn", first: CheckSubscriptions, cause: "订阅都正常",
			want: map[string]string{CheckSubscriptions: StatusWarn}},
		{name: "withheld with no pin facts still does not blame subscriptions", change: func(f *Facts) {
			f.Dataplane.Withheld = map[string]int{"pinned_node_unavailable": 2}
		}, verdict: "warn", first: CheckSubscriptions, cause: "订阅都正常"},
		{name: "failing profile is a warning", change: func(f *Facts) {
			f.Client.Value.Profiles[0].FailureCode = "HTTP 403"
		}, verdict: "warn", first: CheckSubscriptions},
		{name: "verge running", change: func(f *Facts) {
			f.Client.Value.Verge = VergeFact{ServiceActive: true, Processes: []string{"verge-mihomo"}}
		}, verdict: "fail", first: CheckConflicts, cause: "Clash Verge"},
		{name: "foreign tun without coexist", change: func(f *Facts) {
			f.Client.Value.ForeignTUN = []string{"tun0"}
		}, verdict: "fail", first: CheckConflicts},
		{name: "foreign tun with coexist passes", change: func(f *Facts) {
			f.Client.Value.ForeignTUN, f.Client.Value.Coexist = []string{"Meta"}, "foreign_tun"
			f.RouteDevice.Value = "Meta"
			f.DNS.Value.FakeIP = false
		}, verdict: "ok", want: map[string]string{CheckConflicts: StatusPass, CheckTUN: StatusPass, CheckDNS: StatusPass}},
		{name: "other mihomo", change: func(f *Facts) {
			f.Processes.Value = append(f.Processes.Value, Process{PID: 7, Comm: "mihomo"})
		}, verdict: "warn", first: CheckConflicts},
		{name: "system proxy reads back wrong", change: func(f *Facts) {
			f.Client.Value.SystemProxy.Applied = false
		}, verdict: "fail", first: CheckSystemProxy, cause: "桌面没在用"},
		{name: "system proxy off is skipped", change: func(f *Facts) {
			f.Client.Value.SystemProxy = SystemProxyFact{}
		}, verdict: "ok", want: map[string]string{CheckSystemProxy: StatusSkip}},
		{name: "tun withheld", change: func(f *Facts) {
			f.Client.Value.TUN.Active, f.Client.Value.TUN.ActiveReason = false, "withheld"
		}, verdict: "fail", first: CheckTUN, cause: "另一个 TUN"},
		{name: "route held by another device", change: func(f *Facts) {
			f.RouteDevice.Value = "Meta"
		}, verdict: "fail", first: CheckTUN, cause: "默认路由被 Meta 占着"},
		{name: "dns not hijacked", change: func(f *Facts) {
			f.DNS.Value.FakeIP = false
		}, verdict: "warn", first: CheckDNS},
		{name: "dns fails", change: func(f *Facts) {
			f.DNS = Probe[DNSFact]{Ran: true, Err: "no such host", Value: DNSFact{Host: "www.google.com"}}
		}, verdict: "fail", first: CheckDNS},
		{name: "direct down skips the proxy", change: func(f *Facts) {
			f.Direct.Value = 0
		}, verdict: "fail", first: CheckDirect, want: map[string]string{CheckProxy: StatusSkip}},
		{name: "exit down", change: func(f *Facts) {
			f.Exit.Value.Ms = 0
		}, verdict: "fail", first: CheckProxy, cause: "香港01 不通"},
		{name: "exit slow", change: func(f *Facts) {
			f.Exit.Value.Ms = 1500
		}, verdict: "warn", first: CheckProxy},
		{name: "rejected by rule", change: func(f *Facts) {
			f.Exit.Value.Exit = "REJECT"
		}, verdict: "fail", first: CheckProxy},
		{name: "config failed", change: func(f *Facts) {
			f.Client.Value.LastApplyError = "yaml: line 3"
		}, verdict: "fail", first: CheckConfig, want: map[string]string{CheckProxy: StatusSkip}},
		{name: "status timeout warns", change: func(f *Facts) {
			f.Client = Probe[ClientFacts]{Ran: true, Err: ErrTimeout}
		}, verdict: "warn", first: CheckSystemProxy, want: map[string]string{CheckSystemProxy: StatusWarn, CheckTUN: StatusWarn}},
		{name: "remote tunnel present", change: func(f *Facts) {
			f.Processes.Value = append(f.Processes.Value, Process{PID: 9, Comm: "hxoad"})
		}, verdict: "ok", want: map[string]string{CheckRemote: StatusPass}},
		{name: "server daemon without client layer", change: func(f *Facts) {
			f.Client, f.Direct, f.Exit = Probe[ClientFacts]{}, Probe[int]{}, Probe[ExitFact]{}
		}, verdict: "ok", want: map[string]string{CheckSystemProxy: StatusSkip, CheckDirect: StatusSkip, CheckProxy: StatusSkip}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			facts := healthy()
			test.change(&facts)
			report := Evaluate(facts)
			if len(report.Checks) != len(chain) {
				t.Fatalf("checks = %d, want %d", len(report.Checks), len(chain))
			}
			for index, link := range chain {
				if report.Checks[index].ID != link.id {
					t.Fatalf("check %d = %s, want %s (chain order)", index, report.Checks[index].ID, link.id)
				}
			}
			if report.Verdict != test.verdict || report.First != test.first {
				t.Fatalf("verdict = %s first %s (%s), want %s first %s", report.Verdict, report.First, report.Summary, test.verdict, test.first)
			}
			got := statuses(report)
			for id, want := range test.want {
				if got[id] != want {
					t.Errorf("%s = %s, want %s", id, got[id], want)
				}
			}
			if test.cause != "" && !strings.Contains(report.Summary, test.cause) {
				t.Errorf("summary %q lacks %q", report.Summary, test.cause)
			}
			for _, check := range report.Checks {
				if (check.Status == StatusFail || check.Status == StatusWarn) && (check.Cause == "" || check.Fix == "") {
					t.Errorf("%s %s without cause or fix: %+v", check.ID, check.Status, check)
				}
			}
		})
	}
}

func TestEvaluateSkipNamesTheFailedBase(t *testing.T) {
	facts := healthy()
	facts.Dataplane.Running = false
	for _, check := range Evaluate(facts).Checks {
		if check.ID == CheckProxy && check.Detail != "先修好「数据面 Mihomo」" {
			t.Fatalf("proxy detail = %q, want the root failure named", check.Detail)
		}
	}
}

// With no failing subscription the withheld listeners get repin_listeners and
// examples naming listener and dead node, never the refresh-the-link advice.
func TestWithheldPinsOfferRepin(t *testing.T) {
	facts := healthy()
	facts.Dataplane.Withheld = map[string]int{"pinned_node_unavailable": 3, "bridge_absent": 1}
	facts.Pins = Probe[[]PinFact]{Ran: true, Value: []PinFact{
		{Listener: "pq7965", Node: "https 129.153.93.183", Replacement: "美国LisaMNZ-rl"},
		{Listener: "pq7966", Node: "https 38.28.193.39", Replacement: "美国极速07-rl"},
		{Listener: "harklane-04", Node: "日本 63"},
	}}
	check := evalSubscriptions(facts)
	if check.Action != ActionRepinListeners || check.Status != StatusWarn {
		t.Fatalf("check = %+v, want a repin_listeners warning", check)
	}
	for _, want := range []string{"3 个监听器钉住的节点已下线", "pq7965 → https 129.153.93.183", "bridge_absent"} {
		if !strings.Contains(check.Detail, want) {
			t.Errorf("detail %q lacks %q", check.Detail, want)
		}
	}
	if !strings.Contains(check.Fix, "把 2 个改钉") || !strings.Contains(check.Fix, "另 1 个") || strings.Contains(check.Fix, "403") {
		t.Errorf("fix %q", check.Fix)
	}

	facts.Pins.Value = facts.Pins.Value[2:]
	if check := evalSubscriptions(facts); check.Action != "" {
		t.Fatalf("nothing to move must offer no action: %+v", check)
	}

	facts.Subscriptions.Value = []SourceFact{{Kind: "server", Name: "主力", Enabled: true, FailureCode: "http_403"}}
	if check := evalSubscriptions(facts); check.Action != ActionRefreshSources || check.Status != StatusFail {
		t.Fatalf("a failing subscription still comes first: %+v", check)
	}
}

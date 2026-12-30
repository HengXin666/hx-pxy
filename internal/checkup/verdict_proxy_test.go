package checkup

import (
	"context"
	"strings"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

const (
	kdeLabel       = "KDE 系统代理 (kioslaverc)"
	gsettingsLabel = "GSettings 系统代理 (Firefox, Chrome, GTK 应用读它)"
)

func backendAt(name, label string, port int, listening bool, owner string) ProxyBackendFact {
	return ProxyBackendFact{Name: name, Label: label, Mode: "manual", Host: "127.0.0.1", Port: port, Listening: listening, Owner: owner}
}

func systemProxyCheck(t *testing.T, facts Facts) Check {
	t.Helper()
	for _, check := range Evaluate(facts).Checks {
		if check.ID == CheckSystemProxy {
			return check
		}
	}
	t.Fatal("no system proxy check")
	return Check{}
}

// The owner's KDE machine: kioslaverc right, GSettings left at 12334.
func TestSystemProxyFlagsADeadBackendBehindAGoodOne(t *testing.T) {
	facts := healthy()
	facts.ProxyBackends = Probe[[]ProxyBackendFact]{Ran: true, Value: []ProxyBackendFact{
		backendAt("kde", kdeLabel, 7897, true, ProxyOwnerHXPxy),
		backendAt("gsettings", gsettingsLabel, 12334, false, ProxyOwnerHXPxy),
		{Name: "environment.d/90-hx-pxy.conf", Label: "environment.d/90-hx-pxy.conf", Mode: "none"},
	}}
	check := systemProxyCheck(t, facts)
	if check.Status != StatusFail || check.Action != ActionOpenEnvFix {
		t.Fatalf("check = %+v", check)
	}
	for _, want := range []string{"127.0.0.1:7897 在听", "GSettings 系统代理 (Firefox, Chrome, GTK 应用读它): 127.0.0.1:12334 没有程序在听", "不用代理"} {
		if !strings.Contains(check.Detail, want) {
			t.Errorf("detail %q lacks %q", check.Detail, want)
		}
	}
	if !strings.Contains(check.Cause, "12334") || !strings.Contains(check.Cause, "hx-pxy") || !strings.Contains(check.Cause, "Firefox") {
		t.Errorf("cause = %q", check.Cause)
	}
}

func TestSystemProxyDeadBackendFailsEvenWithTheSwitchOff(t *testing.T) {
	facts := healthy()
	facts.Client.Value.SystemProxy = SystemProxyFact{}
	facts.ProxyBackends = Probe[[]ProxyBackendFact]{Ran: true, Value: []ProxyBackendFact{
		backendAt("gsettings", gsettingsLabel, 7897, false, ProxyOwnerVerge),
		backendAt("kde", kdeLabel, 2334, false, ""),
	}}
	check := systemProxyCheck(t, facts)
	if check.Status != StatusFail || !strings.Contains(check.Cause, "2 处") {
		t.Fatalf("check = %+v", check)
	}
}

func TestSystemProxyWarnsOnABackendAtAnotherLivePort(t *testing.T) {
	facts := healthy()
	facts.ProxyBackends = Probe[[]ProxyBackendFact]{Ran: true, Value: []ProxyBackendFact{
		backendAt("kde", kdeLabel, 7897, true, ProxyOwnerHXPxy),
		backendAt("gsettings", gsettingsLabel, 7890, true, ProxyOwnerVerge),
	}}
	check := systemProxyCheck(t, facts)
	if check.Status != StatusWarn || !strings.Contains(check.Cause, "GSettings") || !strings.Contains(check.Cause, "7897") {
		t.Fatalf("check = %+v", check)
	}
	facts.Client.Value.SystemProxy = SystemProxyFact{}
	if check := systemProxyCheck(t, facts); check.Status != StatusSkip || !strings.Contains(check.Detail, "7890 在听") {
		t.Fatalf("switch off = %+v", check)
	}
}

func TestSystemProxyAllBackendsAtTheMixedPortPass(t *testing.T) {
	facts := healthy()
	facts.ProxyBackends = Probe[[]ProxyBackendFact]{Ran: true, Value: []ProxyBackendFact{
		backendAt("kde", kdeLabel, 7897, true, ProxyOwnerHXPxy),
		backendAt("gsettings", gsettingsLabel, 7897, true, ProxyOwnerHXPxy),
	}}
	if check := systemProxyCheck(t, facts); check.Status != StatusPass || !strings.Contains(check.Detail, "GSettings") {
		t.Fatalf("check = %+v", check)
	}
	facts.ProxyBackends = Probe[[]ProxyBackendFact]{Ran: true, Err: ErrTimeout}
	if check := systemProxyCheck(t, facts); check.Status != StatusPass {
		t.Fatalf("unread backends fall back to the read-back: %+v", check)
	}
}

type fakeProxies []ProxyBackendFact

func (f fakeProxies) ProxyBackends(context.Context) ([]ProxyBackendFact, error) { return f, nil }

func TestRunReadsTheProxyBackends(t *testing.T) {
	client := &fakeClient{exit: "DIRECT", delays: map[string]int{"DIRECT": 50}}
	client.status.SystemProxy = clientprofile.SystemProxyStatus{Enabled: true, Applied: true, Desktop: "kde"}
	service := newTestService(client)
	service.sources.Proxies = fakeProxies{backendAt("gsettings", gsettingsLabel, 12334, false, ProxyOwnerHXPxy)}
	service.Repairs().Offer(ActionOpenEnvFix)
	report, err := service.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var check Check
	for _, c := range report.Checks {
		if c.ID == CheckSystemProxy {
			check = c
		}
	}
	if check.Status != StatusFail || !check.Repairable || report.First != CheckSystemProxy {
		t.Fatalf("check = %+v, first %s", check, report.First)
	}
}

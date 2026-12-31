package usage

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

type fakeApps map[string][2]string

func (f fakeApps) Lookup(path, process string) (string, string, bool) {
	if app, ok := f[process]; ok {
		return app[0], app[1], true
	}
	return "", "", false
}

func TestIdentifyPrefersListenerThenAppThenDeviceThenLocal(t *testing.T) {
	apps := fakeApps{"code": {"Visual Studio Code", "vscode"}}
	cases := []struct {
		name string
		flow Flow
		want Identity
	}{
		{"listener with slot and process", Flow{Inbound: "hx-in-abc", InboundUser: "slot1", Process: "code", ProcessPath: "/usr/bin/code"},
			Identity{Key: "service:hx-in-abc/slot1|code", Kind: KindService, Label: "hx-in-abc", App: "Visual Studio Code", Process: "code", Path: "/usr/bin/code", Icon: "vscode", Inbound: "hx-in-abc", User: "slot1"}},
		{"app by path, display name", Flow{Process: "code", ProcessPath: "/usr/bin/code", Inbound: "DEFAULT-TUN", InboundType: "Tun", Source: "198.18.0.1:5000"},
			Identity{Key: "app:/usr/bin/code", Kind: KindApp, Label: "Visual Studio Code", App: "Visual Studio Code", Process: "code", Path: "/usr/bin/code", Icon: "vscode", Source: "198.18.0.1"}},
		{"app without a desktop entry keeps the process name", Flow{ProcessPath: "/opt/bin/claude"},
			Identity{Key: "app:/opt/bin/claude", Kind: KindApp, Label: "claude", App: "claude", Process: "claude", Path: "/opt/bin/claude"}},
		{"lan device", Flow{Source: "192.168.1.20:5555", InboundType: "HTTP"},
			Identity{Key: "device:192.168.1.20", Kind: KindDevice, Label: "192.168.1.20", Source: "192.168.1.20"}},
		{"tun address without process is this machine", Flow{Source: "198.18.0.1:5555", InboundType: "Tun"},
			Identity{Key: "local:tun", Kind: KindLocal, Label: "本机 · Tun"}},
		{"loopback", Flow{Source: "127.0.0.1:1"}, Identity{Key: "local:unknown", Kind: KindLocal, Label: "本机"}},
		{"agent through the fastest exit", Flow{Inbound: "hx-fastest", InboundType: "Mixed", Process: "claude", Source: "127.0.0.1:4000"},
			Identity{Key: "agent:hx-fastest|claude", Kind: KindAgent, Label: "最快出口 · claude", App: "claude", Process: "claude", Inbound: "hx-fastest", Source: "127.0.0.1"}},
		{"agent through the entry hub", Flow{Inbound: "hxe-hub", InboundUser: "hxe-node-1"},
			Identity{Key: "agent:hxe-hub", Kind: KindAgent, Label: "统一入口", Inbound: "hxe-hub", User: "hxe-node-1"}},
	}
	for _, c := range cases {
		got := Identify(c.flow, apps)
		got.Caller, got.Chain = "", nil // TestIdentifyNamesTheCallerByItsUnit covers them
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

// Two python3 processes under different webx services are two consumers named by their service, with the
// chain service -> unit -> process; a desktop app keeps its display name over its menu scope.
func TestIdentifyNamesTheCallerByItsUnit(t *testing.T) {
	apps := fakeApps{"code": {"Visual Studio Code", "vscode"}}
	webx := func(service string, pid int) Owner {
		return Owner{PID: pid, Process: "python3", Service: service, Unit: "hxwebx-" + service + ".scope", Raw: "hxwebx-" + service + "-1767.scope"}
	}
	a := Identify(Flow{ProcessPath: "/usr/bin/python3", Source: "198.18.0.1:5000", Owner: webx("hark2api", 41)}, apps)
	b := Identify(Flow{ProcessPath: "/usr/bin/python3", Source: "198.18.0.1:5001", Owner: webx("pq-runner", 42)}, apps)
	if a.Key == b.Key || a.Label != "hark2api" || b.Label != "pq-runner" {
		t.Fatalf("webx services not told apart: %+v / %+v", a, b)
	}
	if want := []string{"webx 服务 hark2api", "hxwebx-hark2api-1767.scope", "python3 (pid 41)"}; !reflect.DeepEqual(a.Chain, want) {
		t.Fatalf("chain = %v, want %v", a.Chain, want)
	}
	unit := Identify(Flow{ProcessPath: "/usr/bin/node", Owner: Owner{PID: 7, Process: "node", Unit: "hx-island.service", Raw: "hx-island.service"}}, apps)
	if unit.Label != "hx-island" || unit.Key != "app:/usr/bin/node@hx-island.service" {
		t.Fatalf("unit caller = %+v", unit)
	}
	desktop := Identify(Flow{Process: "code", ProcessPath: "/usr/bin/code", Owner: Owner{PID: 9, Process: "code", Desktop: "code", Unit: "app-code.scope"}}, apps)
	if desktop.Label != "Visual Studio Code" || desktop.Key != "app:/usr/bin/code" {
		t.Fatalf("desktop caller = %+v", desktop)
	}
	listener := Identify(Flow{Inbound: "hx-in-abc", InboundUser: "pq7960", ProcessPath: "/usr/bin/python3", Owner: webx("hark2api", 41)}, apps)
	if listener.Kind != KindService || listener.Caller != "hark2api" || listener.Key != "service:hx-in-abc/pq7960|python3@svc:hark2api" {
		t.Fatalf("listener caller = %+v", listener)
	}
	agent := Identify(Flow{Inbound: "hxe-hub", ProcessPath: "/usr/bin/python3", Owner: webx("hark2api", 41)}, apps)
	if agent.Label != "统一入口 · hark2api" || agent.Key != "agent:hxe-hub|python3@svc:hark2api" {
		t.Fatalf("agent caller = %+v", agent)
	}
}

func TestHopsReadFromConsumerToNode(t *testing.T) {
	if got := Hops([]string{"HK 01", "自动选择", "节点选择"}); !reflect.DeepEqual(got, []string{"节点选择", "自动选择", "HK 01"}) {
		t.Fatalf("hops %v", got)
	}
	if got := Hops(nil); !reflect.DeepEqual(got, []string{"DIRECT"}) {
		t.Fatalf("empty chain %v", got)
	}
}

func TestLedgerSumsWindowAndJoinsLiveSample(t *testing.T) {
	base := time.Date(2026, 12, 29, 10, 0, 30, 0, time.UTC)
	ledger := NewLedger()
	browser := Flow{Process: "firefox", Chains: []string{"HK 01", "节点选择"}, Rule: "Match", UpDelta: 100, DownDelta: 1000, UpRate: 10, DownRate: 100}
	agent := Flow{Inbound: "hx-in-agent", Chains: []string{"JP 02", "Agent"}, Rule: "InboundName", RulePayload: "hx-in-agent", UpDelta: 5, DownDelta: 50, UpRate: 1, DownRate: 2}
	ledger.Observe(base, []Flow{browser, agent}, nil)
	ledger.Observe(base.Add(time.Minute), []Flow{browser}, nil)

	view := ledger.View(base.Add(time.Minute+time.Second), Window15m)
	if view.Total != (Counter{Up: 205, Down: 2050}) {
		t.Fatalf("total %+v", view.Total)
	}
	if len(view.Series) != 15 || view.Series[13].Down != 1050 || view.Series[14].Down != 1000 {
		t.Fatalf("series %+v", view.Series)
	}
	if len(view.Consumers) != 2 || view.Consumers[0].Key != "app:firefox" {
		t.Fatalf("consumers %+v", view.Consumers)
	}
	firefox := view.Consumers[0]
	if firefox.Bytes.Down != 2000 || firefox.Rate.Down != 100 || firefox.Connections != 1 {
		t.Fatalf("firefox usage %+v", firefox.Usage)
	}
	wantChain := []Chain{{Hops: []string{"节点选择", "HK 01"}, Rule: "Match", Connections: 1}}
	if !reflect.DeepEqual(firefox.Chains, wantChain) || !reflect.DeepEqual(firefox.Groups, []string{"节点选择"}) {
		t.Fatalf("firefox route %+v %+v", firefox.Chains, firefox.Groups)
	}
	agentView := view.Consumers[1]
	if agentView.Kind != KindService || agentView.Connections != 0 || agentView.Bytes.Down != 50 {
		t.Fatalf("agent is in the window but not live: %+v", agentView)
	}
	if len(view.Nodes) != 2 || view.Nodes[0].Name != "HK 01" || !reflect.DeepEqual(view.Nodes[0].Consumers, []string{"app:firefox"}) {
		t.Fatalf("nodes %+v", view.Nodes)
	}

	stale := ledger.View(base.Add(time.Minute+10*time.Second), Window15m)
	if stale.Consumers[0].Connections != 0 || stale.Consumers[0].Rate != (Counter{}) || len(stale.Consumers[0].Chains) != 0 {
		t.Fatalf("a stale sample still shows live numbers: %+v", stale.Consumers[0])
	}
}

func TestLedgerRollsBucketsOut(t *testing.T) {
	base := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	ledger := NewLedger()
	ledger.Observe(base, []Flow{{Process: "old", DownDelta: 7}}, nil)
	ledger.Observe(base.Add(90*time.Minute), []Flow{{Process: "new", DownDelta: 3}}, nil)
	now := base.Add(90 * time.Minute)
	if hour := ledger.View(now, Window1h); hour.Total.Down != 3 {
		t.Fatalf("1h window still holds the old minute: %+v", hour.Total)
	}
	if day := ledger.View(now, Window24h); day.Total.Down != 10 || len(day.Series) != 24 {
		t.Fatalf("24h window %+v points %d", day.Total, len(day.Series))
	}
	ledger.Observe(base.Add(26*time.Hour), nil, nil)
	if day := ledger.View(base.Add(26*time.Hour), Window24h); day.Total.Down != 0 {
		t.Fatalf("a day-old hour survived the ring: %+v", day.Total)
	}
}

func TestLedgerFoldsKeysPastTheCapIntoOther(t *testing.T) {
	at := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	flows := make([]Flow, MaxKeys+5)
	for index := range flows {
		flows[index] = Flow{Process: fmt.Sprintf("p%03d", index), DownDelta: 1}
	}
	ledger := NewLedger()
	ledger.Observe(at, flows, nil)
	view := ledger.View(at, Window15m)
	if len(view.Consumers) != maxConsumers {
		t.Fatalf("consumers %d", len(view.Consumers))
	}
	other := false
	for _, consumer := range ledger.View(at.Add(time.Hour), Window24h).Consumers {
		other = other || (consumer.Key == Other && consumer.Bytes.Down == 5 && consumer.Label == "其他")
	}
	if !other {
		t.Fatal("no 其他 entry carries the overflow")
	}
	if view.Total.Down != int64(MaxKeys+5) {
		t.Fatalf("total lost bytes: %+v", view.Total)
	}
}

func TestParseWindow(t *testing.T) {
	for value, want := range map[string]Window{"": Window1h, "15m": Window15m, "24h": Window24h} {
		if got, err := ParseWindow(value); err != nil || got != want {
			t.Errorf("%q -> %q %v", value, got, err)
		}
	}
	if _, err := ParseWindow("7d"); err == nil {
		t.Error("7d accepted")
	}
}

func TestGroupHealth(t *testing.T) {
	health := GroupHealth([]Member{{Delay: 80, Alive: true}, {Delay: 250, Alive: true}, {Delay: 1500, Alive: true}, {Alive: false}, {Alive: true}})
	if health.Size != 5 || health.Alive != 3 || health.Dead != 1 || health.Untested != 1 {
		t.Fatalf("counts %+v", health)
	}
	if health.AliveRatio != 0.75 || health.P50 != 250 || health.P90 != 250 {
		t.Fatalf("ratio / percentiles %+v", health)
	}
	counts := []int{}
	for _, b := range health.Latency {
		counts = append(counts, b.Count)
	}
	if !reflect.DeepEqual(counts, []int{1, 0, 1, 0, 0, 1}) {
		t.Fatalf("latency buckets %v", counts)
	}
	if empty := GroupHealth(nil); empty.AliveRatio != 0 || len(empty.Latency) != 6 {
		t.Fatalf("empty %+v", empty)
	}
}

func TestDesktopAppsNameProcessesFromEntries(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("code.desktop", "[Desktop Entry]\nName=Visual Studio Code\nName[zh_CN]=VS Code 中文\nExec=env FOO=1 /usr/share/code/code --unity-launch %F\nIcon=vscode\n[Desktop Action new]\nName=New Window\n")
	write("org.telegram.desktop.desktop", "[Desktop Entry]\nName=Telegram\nExec=/usr/bin/flatpak run org.telegram.desktop\nStartupWMClass=TelegramDesktop\nIcon=org.telegram.desktop\n")
	write("hidden.desktop", "[Desktop Entry]\nName=Hidden\nExec=hidden\nNoDisplay=true\n")
	apps := &DesktopApps{dirs: []string{dir, filepath.Join(dir, "missing")}, now: time.Now}
	check := func(path, process, want string) {
		t.Helper()
		got, _, ok := apps.Lookup(path, process)
		if (want == "") == ok || got != want {
			t.Errorf("Lookup(%q, %q) = %q %v, want %q", path, process, got, ok, want)
		}
	}
	check("/usr/share/code/code", "code", "VS Code 中文")
	check("", "TelegramDesktop", "Telegram")
	check("", "flatpak", "")
	check("", "hidden", "")
	if _, icon, _ := apps.Lookup("", "code"); icon != "vscode" {
		t.Errorf("icon %q", icon)
	}
	if strings.Contains(fmt.Sprint(apps.byExec), "New Window") {
		t.Error("an action group leaked into the entry")
	}
}

func TestNodeUsageKeepsWhoUsedANodeAfterTheyLeft(t *testing.T) {
	base := time.Date(2026, 12, 29, 10, 0, 30, 0, time.UTC)
	ledger := NewLedger()
	browser := Flow{Process: "firefox", Chains: []string{"HK 01", "节点选择"}, UpDelta: 10, DownDelta: 5000}
	editor := Flow{Process: "code", Chains: []string{"HK 01", "节点选择"}, UpDelta: 10, DownDelta: 100}
	other := Flow{Process: "curl", Chains: []string{"JP 02", "日本"}, UpDelta: 1, DownDelta: 1}
	ledger.Observe(base, []Flow{browser, editor, other}, nil)
	ledger.Observe(base.Add(2*time.Minute), nil, nil) // everyone left; the live sample is empty

	nodes := ledger.NodeUsage(base.Add(2*time.Minute), Window1h)
	hk := nodes["HK 01"]
	if want := []string{"app:firefox", "app:code"}; !reflect.DeepEqual(hk.Recent, want) {
		t.Fatalf("recent users of HK 01 = %v, want %v (most bytes first)", hk.Recent, want)
	}
	if hk.Connections != 0 || len(hk.Consumers) != 0 {
		t.Fatalf("nobody is on HK 01 now: %+v", hk)
	}
	if got := nodes["JP 02"].Recent; !reflect.DeepEqual(got, []string{"app:curl"}) {
		t.Fatalf("JP 02 recent %v", got)
	}
	groups := ledger.View(base.Add(2*time.Minute), Window1h).Groups
	for _, group := range groups {
		if group.Name == "节点选择" && !reflect.DeepEqual(group.Recent, []string{"app:firefox", "app:code"}) {
			t.Fatalf("group recent %v", group.Recent)
		}
	}
	if id, ok := ledger.Consumer("app:firefox"); !ok || id.Label != "firefox" {
		t.Fatalf("consumer identity %+v %v", id, ok)
	}
}

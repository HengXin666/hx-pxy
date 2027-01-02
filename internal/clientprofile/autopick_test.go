package clientprofile

import (
	"context"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/clientprofile/groupsdelta"
)

// An airport document whose select group starts on a dead node, as Mihomo
// starts every select group on its first member.
func airportGroups(now string) []Group {
	return []Group{
		{Name: "🚀 节点选择", Type: "select", Now: now, All: []groupsdelta.GroupMember{
			{Name: "香港 01 (维护中)"}, {Name: "日本 02"}, {Name: "美国 03"}, {Name: "DIRECT"}}},
		{Name: "GLOBAL", Type: "select", Now: "DIRECT", All: []groupsdelta.GroupMember{
			{Name: "DIRECT"}, {Name: "🚀 节点选择"}}},
	}
}

func newAirport(t *testing.T, now string) (*Service, *fakeDataplane, string) {
	t.Helper()
	service, dataplane, _ := newTestService(t)
	dataplane.groups = airportGroups(now)
	dataplane.rules = []Rule{{Type: "GeoIP", Payload: "CN", Proxy: "DIRECT"}, {Type: "Match", Proxy: "🚀 节点选择"}}
	dataplane.proxyDelays = map[string]int{"香港 01 (维护中)": 0}
	dataplane.delays = map[string]int{"日本 02": 80, "美国 03": 35, "DIRECT": 1}
	view := createLocal(t, service, "机场", "proxies: []\nproxy-groups: []\nrules: [MATCH,DIRECT]\n")
	return service, dataplane, view.ID
}

// The first profile is activated as it is added; no second click.
func TestTheFirstProfileIsActivatedOffADeadNode(t *testing.T) {
	service, dataplane, id := newAirport(t, "香港 01 (维护中)")
	if settings, _ := service.Settings(context.Background()); settings.ActiveProfile != id {
		t.Fatalf("active %q, want the first profile %q", settings.ActiveProfile, id)
	}
	if got := dataplane.selections["🚀 节点选择"]; got != "美国 03" {
		t.Fatalf("entry group on %q, want the fastest answering node 美国 03", got)
	}
	if _, touched := dataplane.selections["GLOBAL"]; touched {
		t.Fatal("rule mode must leave GLOBAL alone")
	}
}

func TestAPickTheUserMadeIsKept(t *testing.T) {
	service, dataplane, id := newAirport(t, "香港 01 (维护中)")
	ctx := context.Background()
	if err := service.ActivateProfile(ctx, id, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := service.SelectGroup(ctx, "🚀 节点选择", "香港 01 (维护中)", nil); err != nil {
		t.Fatal(err)
	}
	if err := service.SetMode(ctx, ModeRule, nil); err != nil { // any change re-applies
		t.Fatal(err)
	}
	if got := dataplane.selections["🚀 节点选择"]; got != "香港 01 (维护中)" {
		t.Fatalf("user's pick replaced by %q", got)
	}
}

func TestAWorkingCurrentNodeIsNotTouched(t *testing.T) {
	service, dataplane, id := newAirport(t, "日本 02")
	if err := service.ActivateProfile(context.Background(), id, nil); err != nil {
		t.Fatal(err)
	}
	if got, touched := dataplane.selections["🚀 节点选择"]; touched {
		t.Fatalf("healthy entry group switched to %q", got)
	}
}

func TestGlobalModeGoesThroughTheEntryGroupNotDirect(t *testing.T) {
	service, dataplane, id := newAirport(t, "香港 01 (维护中)")
	ctx := context.Background()
	if err := service.ActivateProfile(ctx, id, nil); err != nil {
		t.Fatal(err)
	}
	if err := service.SetMode(ctx, ModeGlobal, nil); err != nil {
		t.Fatal(err)
	}
	if got := dataplane.selections["GLOBAL"]; got != "🚀 节点选择" {
		t.Fatalf("GLOBAL on %q, want the MATCH target", got)
	}
}

func TestAnUnchosenGlobalModeIsMovedToRuleOnce(t *testing.T) {
	service, _, database := newTestService(t)
	ctx := context.Background()
	if err := database.SetMetadata(ctx, SettingsMetadataKey, `{"mode":"global","role":"desktop","ports":{"mixed":7897}}`); err != nil {
		t.Fatal(err)
	}
	if err := service.Startup(ctx); err != nil {
		t.Fatal(err)
	}
	status, err := service.Status(ctx)
	if err != nil || status.Mode != ModeRule || status.ModeNotice != ModeNoticeLeftGlobal {
		t.Fatalf("mode %q notice %q (%v), want rule with left_global", status.Mode, status.ModeNotice, err)
	}
	// the user wants global after all: that is a choice, and it stays
	if err := service.SetMode(ctx, ModeGlobal, nil); err != nil {
		t.Fatal(err)
	}
	if err := service.Startup(ctx); err != nil {
		t.Fatal(err)
	}
	status, _ = service.Status(ctx)
	if status.Mode != ModeGlobal || status.ModeNotice != "" {
		t.Fatalf("chosen global became %q notice %q", status.Mode, status.ModeNotice)
	}
}

// The automatic pick is a switch: what still hangs on the dead first member
// closes, in either mode that closes (smart closes all on a dead member).
func TestAutoPickClosesWhatTheDeadNodeHeld(t *testing.T) {
	service, dataplane, _ := newTestService(t)
	dataplane.groups = airportGroups("香港 01 (维护中)")
	dataplane.rules = []Rule{{Type: "Match", Proxy: "🚀 节点选择"}}
	dataplane.proxyDelays = map[string]int{"香港 01 (维护中)": 0}
	dataplane.delays = map[string]int{"美国 03": 35}
	dataplane.connections = []Connection{
		{ID: "stuck", Chains: []string{"香港 01 (维护中)", "🚀 节点选择"}},
		{ID: "direct", Chains: []string{"DIRECT"}},
	}
	createLocal(t, service, "机场", "proxies: []\nproxy-groups: []\nrules: [MATCH,DIRECT]\n")
	if got := dataplane.closedIDs(); len(got) != 1 || got[0] != "stuck" {
		t.Fatalf("closed %v, want the connection stuck on the dead node", got)
	}
}

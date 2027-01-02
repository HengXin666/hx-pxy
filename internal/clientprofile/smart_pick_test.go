package clientprofile

import (
	"context"
	"testing"
	"time"

	"github.com/HengXin666/hx-pxy/internal/clientprofile/groupsdelta"
	"github.com/HengXin666/hx-pxy/internal/clientprofile/smartpick"
	"github.com/HengXin666/hx-pxy/internal/store"
)

const smartEntry = "🚀 节点选择"

func newSmartPick(t *testing.T) (*Service, *fakeDataplane) {
	t.Helper()
	service, dataplane, database := newTestService(t)
	service.ipAudit = newIPAuditRunner(testAuditor(), database)
	service.speed = newSpeedSampler(database)
	dataplane.groups = []Group{{Name: smartEntry, Type: "select", Now: "日本 慢", All: []groupsdelta.GroupMember{
		{Name: "日本 慢", Region: "JP"}, {Name: "日本 快", Region: "JP"}, {Name: "美国 01", Region: "US"},
		{Name: "香港 名不副实", Region: "HK"}, {Name: "剩余流量 12 GB", Placeholder: true}, {Name: "DIRECT"}}}}
	dataplane.rules = []Rule{{Type: "Match", Proxy: smartEntry}}
	dataplane.delays = map[string]int{"日本 慢": 400, "日本 快": 60, "美国 01": 50, "香港 名不副实": 80}
	view := createLocal(t, service, "机场", "proxies: []\nproxy-groups: []\nrules: [MATCH,DIRECT]\n")
	ctx := context.Background()
	if err := service.ActivateProfile(ctx, view.ID, nil); err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC()
	for node, median := range map[string]float64{"日本 慢": 1_000_000, "日本 快": 10_000_000} {
		if err := database.PutClientSpeed(ctx, store.ClientSpeedRecord{Node: node, Source: SpeedSourceAuto, TestedAt: at,
			MedianBps: median, Destinations: "[]"}); err != nil {
			t.Fatal(err)
		}
	}
	// the audit locates 香港 名不副实 in Japan: the slot reads the audit, not the name
	if err := database.PutClientIPAudits(ctx, []store.ClientIPAuditRecord{
		{Node: "日本 快", Type: "datacenter", Grade: "A", Country: "JP", CheckedAt: at},
		{Node: "香港 名不副实", Type: "residential", Grade: "D", Country: "JP", CheckedAt: at},
	}); err != nil {
		t.Fatal(err)
	}
	return service, dataplane
}

func slotOf(t *testing.T, service *Service, id string) SmartSlot {
	t.Helper()
	slot, err := service.smartSlot(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return slot
}

func TestSmartPickSwitchesAfterTwoBetterRounds(t *testing.T) {
	service, dataplane := newSmartPick(t)
	ctx := context.Background()
	if _, err := service.SetSmartSlot(ctx, "default:jp", true); err != nil {
		t.Fatal(err)
	}
	service.smartPickRound(ctx)
	slot := slotOf(t, service, "default:JP")
	if slot.Reason != smartpick.ReasonConfirming || slot.Current != "日本 慢" || slot.Pending == nil || slot.Pending.Node != "日本 快" {
		t.Fatalf("first round = %+v, want confirming 日本 快", slot)
	}
	if slot.Candidates != 3 || slot.Best == nil || slot.Best.Node != "日本 快" || slot.Score == nil || slot.Score.Node != "日本 慢" {
		t.Fatalf("first round scores = %+v", slot)
	}
	service.smartPickRound(ctx)
	if got := dataplane.selections[smartEntry]; got != "日本 快" {
		t.Fatalf("entry on %q after two better rounds, want 日本 快", got)
	}
	slot = slotOf(t, service, "default:JP")
	if slot.Reason != smartpick.ReasonBetter || slot.LastSwitch == nil || slot.LastSwitch.From != "日本 慢" || slot.Pinned {
		t.Fatalf("second round = %+v", slot)
	}
	service.smartPickRound(ctx)
	if slot = slotOf(t, service, "default:JP"); slot.Reason != smartpick.ReasonKeepBest {
		t.Fatalf("third round = %+v, want keep_best", slot)
	}
	view, err := service.SmartPick(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, slot := range view.Slots {
		ids[slot.ID] = slot.Enabled
	}
	// 香港 名不副实 exits in Japan by its audit, so there is no HK slot
	_, anyListed := ids["default:any"]
	_, usListed := ids["default:US"]
	if len(ids) != 3 || !anyListed || !usListed || !ids["default:JP"] {
		t.Fatalf("slots = %v, want default:any, default:JP (enabled), default:US", ids)
	}
}

func TestSmartPickNeverOverridesAHandPick(t *testing.T) {
	service, dataplane := newSmartPick(t)
	ctx := context.Background()
	if _, err := service.SetSmartSlot(ctx, "default:JP", true); err != nil {
		t.Fatal(err)
	}
	if _, err := service.SelectGroup(ctx, smartEntry, "日本 慢", nil); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		service.smartPickRound(ctx)
	}
	slot := slotOf(t, service, "default:JP")
	if dataplane.selections[smartEntry] != "日本 慢" || !slot.Pinned || slot.Reason != smartpick.ReasonPinned || slot.Pending != nil {
		t.Fatalf("pinned slot = %+v on %q", slot, dataplane.selections[smartEntry])
	}
	slot, err := service.UnpinSmartSlot(ctx, "default:JP")
	if err != nil {
		t.Fatal(err)
	}
	if slot.Pinned {
		t.Fatalf("unpinned slot still pinned: %+v", slot)
	}
	service.smartPickSlots(ctx, []string{"default:JP"}) // what the wake does
	if dataplane.selections[smartEntry] != "日本 慢" {
		t.Fatal("an unpin must not switch before the hysteresis")
	}
	service.smartPickRound(ctx)
	if got := dataplane.selections[smartEntry]; got != "日本 快" {
		t.Fatalf("entry on %q after unpin and two rounds, want 日本 快", got)
	}
}

func TestSmartPickReplacesADeadNodeAtOnceAndRestoresAfterApply(t *testing.T) {
	service, dataplane := newSmartPick(t)
	ctx := context.Background()
	if _, err := service.SetSmartSlot(ctx, "default:any", true); err != nil {
		t.Fatal(err)
	}
	dataplane.delays["日本 慢"] = 0
	dataplane.proxyDelays = map[string]int{"日本 慢": 0}
	dataplane.connections = []Connection{{ID: "stuck", Chains: []string{"日本 慢", smartEntry}}, {ID: "direct", Chains: []string{"DIRECT"}}}
	service.smartPickRound(ctx)
	if got := dataplane.selections[smartEntry]; got != "日本 快" {
		t.Fatalf("entry on %q, want the best node at once when the current one is dead", got)
	}
	if got := dataplane.closedIDs(); len(got) != 1 || got[0] != "stuck" {
		t.Fatalf("closed %v, want the switch to go through the close path", got)
	}
	if slot := slotOf(t, service, "default:any"); slot.Reason != smartpick.ReasonCurrentGone || slot.Candidates != 4 {
		t.Fatalf("slot = %+v", slot)
	}
	// an apply starts the group on its first member again
	dataplane.delays["日本 慢"] = 400
	_ = dataplane.SelectProxy(ctx, smartEntry, "日本 慢")
	service.smartPickRound(ctx)
	if got := dataplane.selections[smartEntry]; got != "日本 快" {
		t.Fatalf("entry on %q after an apply reset, want the pick put back", got)
	}
	if slot := slotOf(t, service, "default:any"); slot.Reason != smartpick.ReasonRestored {
		t.Fatalf("slot = %+v, want restored_pick", slot)
	}
}

func TestSmartPickOneRegionPerPurposeAndBoundedRounds(t *testing.T) {
	service, _ := newSmartPick(t)
	ctx := context.Background()
	for _, id := range []string{"default:JP", "default:US"} {
		if _, err := service.SetSmartSlot(ctx, id, true); err != nil {
			t.Fatal(err)
		}
	}
	enabled, _ := service.smartEnabled(ctx)
	if enabled["default:JP"] || !enabled["default:US"] {
		t.Fatalf("enabled = %v, want only default:US", enabled)
	}
	for _, id := range []string{"ai:any", "gemini:any", "streaming:any", "residential-clean:any"} {
		if _, err := service.SetSmartSlot(ctx, id, true); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := service.SetSmartSlot(ctx, "bogus:JP", true); err == nil {
		t.Fatal("an unknown purpose must be refused")
	}
	if _, err := service.SetSmartSlot(ctx, "ai:Japan", true); err == nil {
		t.Fatal("a region that is no code must be refused")
	}
	service.smartPickRound(ctx)
	service.smart.mu.Lock()
	evaluated := 0
	for _, state := range service.smart.slots {
		if !state.roundAt.IsZero() {
			evaluated++
		}
	}
	service.smart.mu.Unlock()
	if evaluated != smartPickSlotsPerRound {
		t.Fatalf("one round evaluated %d of 5 slots, want %d", evaluated, smartPickSlotsPerRound)
	}
	if slot := slotOf(t, service, "ai:any"); slot.Reason != smartpick.ReasonNoGroup && slot.Reason != smartpick.ReasonWaiting {
		t.Fatalf("slot without a group = %+v", slot)
	}
	if _, err := service.SetSmartSlot(ctx, "default:US", false); err != nil {
		t.Fatal(err)
	}
	if slot := slotOf(t, service, "default:US"); slot.Enabled || slot.Reason != smartpick.ReasonDisabled {
		t.Fatalf("disabled slot = %+v", slot)
	}
}

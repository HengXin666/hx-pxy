package clientprofile

import (
	"context"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/HengXin666/hx-pxy/internal/ipaudit"
	"github.com/HengXin666/hx-pxy/internal/store"
)

// The first automatic pass after an upgrade must not be noticed: it waits
// for the client to be up and the user idle two minutes, and traces are
// capped per minute
func TestAutoAuditStartsGently(t *testing.T) {
	if autoStartDelay < 2*time.Minute || autoSettle < 2*time.Minute {
		t.Fatalf("start delay %v, settle %v; want at least two minutes", autoStartDelay, autoSettle)
	}
	if perMinute := time.Minute / autoTraceSpacing; perMinute > 120 {
		t.Fatalf("%d traces a minute, want at most 120", perMinute)
	}
	service, dataplane, _, _, _ := autoFixture(t)
	ctx := context.Background()
	settings, err := service.Settings(ctx)
	if err != nil || !settings.IPAudit.Auto {
		t.Fatalf("auto audit is on by default: %+v, %v", settings.IPAudit, err)
	}
	if wait := service.autoUnsettled(); wait != 0 {
		t.Fatalf("no test ever ran, yet unsettled for %v", wait)
	}
	service.ipAudit.auto.lastTest.Store(service.now().Add(-30 * time.Second).UnixNano())
	if wait := service.autoUnsettled(); wait < 89*time.Second || wait > 90*time.Second {
		t.Fatalf("30 s after a test the pass waits %v, want 90 s", wait)
	}
	done := service.userTest()
	if wait := service.autoUnsettled(); wait != autoSettle {
		t.Fatalf("during a test the pass waits %v, want %v", wait, autoSettle)
	}
	dataplane.mu.Lock()
	applies := dataplane.applies
	dataplane.mu.Unlock()
	if wait := service.autoRound(ctx); wait != autoSettle {
		t.Fatalf("a round during a test waits %v, want %v", wait, autoSettle)
	}
	dataplane.mu.Lock()
	applied := dataplane.applies - applies
	dataplane.mu.Unlock()
	if applied != 0 || service.ipAudit.auto.current != nil {
		t.Fatal("an unsettled round must not touch the dataplane or start a pass")
	}
	done()
	if _, err := service.SetIPAutoAudit(ctx, IPAutoUpdate{Auto: new(bool)}); err != nil {
		t.Fatal(err)
	}
	if wait := service.autoRound(ctx); wait != 24*time.Hour {
		t.Fatalf("switched off, the round waits %v, want a day", wait)
	}
}

// HXPXY_AUTO_SCALE=1 runs two passes over 7000 nodes on 350 exits (every
// 50th node dead) and logs both passes' counts for the issue
func TestAutoPassAtScale(t *testing.T) {
	if os.Getenv("HXPXY_AUTO_SCALE") == "" {
		t.Skip("set HXPXY_AUTO_SCALE=1")
	}
	service, dataplane, database, _, _ := autoFixture(t)
	autoTraceSpacing = 0
	exits := map[string]string{}
	members := []GroupMember{}
	for i := range 7000 {
		node := "节点 " + strconv.Itoa(i)
		if i%50 != 49 {
			exit := (i + i/350) % 350 // 20 nodes per exit, its dead one moves
			exits[node] = "198.18." + strconv.Itoa(exit/250) + "." + strconv.Itoa(exit%250+1)
		}
		members = append(members, GroupMember{Name: node})
	}
	dataplane.groups = []Group{{Name: "节点选择", Type: "select", All: members}}
	ports, _ := slotExits(t, dataplane, exits)
	ctx := context.Background()
	leaves, err := service.auditLeaves(ctx)
	if err != nil || len(leaves) != 7000 {
		t.Fatalf("leaves = %d, %v", len(leaves), err)
	}
	run := func(name string, stored map[string]store.ClientIPAuditRecord) IPAutoPass {
		pass := newAutoPass(leaves, stored, 24*time.Hour, service.now())
		started := time.Now()
		service.runAutoPass(ctx, ports, pass, ipaudit.Keys{})
		stats := pass.stats
		t.Logf("%s: nodes=%d traced=%d traceFailed=%d uniqueExits=%d audited=%d cacheHits=%d shared=%d in %v",
			name, stats.Nodes, stats.Traced, stats.TraceFailed, stats.UniqueExits, stats.Audited, stats.CacheHits, stats.Shared,
			time.Since(started).Round(time.Millisecond))
		return stats
	}
	first := run("pass 1", map[string]store.ClientIPAuditRecord{})
	if first.UniqueExits != 350 || first.Audited != 350 || first.TraceFailed != 140 {
		t.Fatalf("pass 1 = %+v", first)
	}
	stored, _ := service.storedSummaries(ctx)
	service.ipAudit.auditor.Cache = ipaudit.NewCache(ipaudit.DefaultTTL, 16)
	service.ipAudit.traced = map[string]time.Time{}
	second := run("pass 2", stored)
	if second.Audited != 0 || second.CacheHits != 6860 {
		t.Fatalf("pass 2 = %+v; every exit is fresh", second)
	}
	if summaries, err := database.ListClientIPAudits(ctx); err == nil {
		t.Logf("node summary rows=%d (full reports stored once per exit)", len(summaries))
	}
}

package clientprofile

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/HengXin666/hx-pxy/internal/ipaudit"
	"github.com/HengXin666/hx-pxy/internal/store"
)

// slotExits serves every audit slot as a forward proxy answering as the
// exit of the node selected on that slot; a node without an exit fails its
// trace. audits counts guest pages per exit, i.e. full audits
func slotExits(t *testing.T, dataplane *fakeDataplane, exits map[string]string) ([]int, *sync.Map) {
	t.Helper()
	audits := &sync.Map{}
	ports := []int{}
	for index := range IPAuditSlots {
		server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			dataplane.mu.Lock()
			ip := exits[dataplane.selections[AuditGroup(index)]]
			dataplane.mu.Unlock()
			if ip == "" {
				writer.WriteHeader(http.StatusBadGateway)
				return
			}
			switch request.URL.Path {
			case "/trace":
				_, _ = writer.Write([]byte("ip=" + ip + "\nloc=US\n"))
			case "/guest":
				count, _ := audits.LoadOrStore(ip, new(int))
				dataplane.mu.Lock()
				*count.(*int)++
				dataplane.mu.Unlock()
				_, _ = writer.Write([]byte("ok"))
			}
		}))
		t.Cleanup(server.Close)
		_, port, _ := net.SplitHostPort(server.Listener.Addr().String())
		value, _ := strconv.Atoi(port)
		ports = append(ports, value)
	}
	return ports, audits
}

func autoFixture(t *testing.T) (*Service, *fakeDataplane, *store.Store, []string, map[string]string) {
	t.Helper()
	service, dataplane, database := newTestService(t)
	service.ipAudit = newIPAuditRunner(testAuditor(), database)
	spacing := autoTraceSpacing
	autoTraceSpacing = time.Millisecond
	t.Cleanup(func() { autoTraceSpacing = spacing })
	exits := map[string]string{}
	members := []GroupMember{}
	nodes := []string{}
	for i := range 9 {
		node := "节点 " + strconv.Itoa(i)
		exits[node] = "203.0.113." + strconv.Itoa(i%3+1)
		nodes = append(nodes, node)
		members = append(members, GroupMember{Name: node})
	}
	nodes = append(nodes, "死节点")
	members = append(members, GroupMember{Name: "死节点"}, GroupMember{Name: "DIRECT"})
	dataplane.groups = []Group{{Name: "节点选择", Type: "select", All: members}}
	return service, dataplane, database, nodes, exits
}

func TestAutoPassAuditsEachExitOnceAndHitsTheCacheAfter(t *testing.T) {
	service, dataplane, database, nodes, exits := autoFixture(t)
	ports, audits := slotExits(t, dataplane, exits)
	ctx := context.Background()
	leaves, err := service.auditLeaves(ctx)
	if err != nil || len(leaves) != len(nodes) {
		t.Fatalf("leaves = %v, %v; want every node, no DIRECT", leaves, err)
	}

	first := newAutoPass(leaves, map[string]store.ClientIPAuditRecord{}, 24*time.Hour, service.now())
	service.runAutoPass(ctx, ports, first, ipaudit.Keys{})
	got := first.stats
	if got.Traced != 10 || got.TraceFailed != 1 || got.UniqueExits != 3 || got.Audited != 3 || got.Shared != 6 || got.CacheHits != 0 {
		t.Fatalf("first pass = %+v", got)
	}
	audits.Range(func(ip, count any) bool {
		if *count.(*int) != 1 {
			t.Fatalf("exit %v audited %d times, want once", ip, *count.(*int))
		}
		return true
	})
	summaries, _ := database.ListClientIPAudits(ctx)
	if len(summaries) != 9 {
		t.Fatalf("summaries = %d, want one per live node", len(summaries))
	}
	report, err := service.IPAuditReport(ctx, "节点 4")
	if err != nil || report.IP != "203.0.113.2" || len(report.Findings) == 0 {
		t.Fatalf("a node sharing an exit reads the exit's report: %+v, %v", report, err)
	}

	stored, _ := service.storedSummaries(ctx)
	service.ipAudit.auditor.Cache = ipaudit.NewCache(ipaudit.DefaultTTL, 16) // a restart: only the store remembers
	second := newAutoPass(leaves, stored, 24*time.Hour, service.now())
	service.runAutoPass(ctx, ports, second, ipaudit.Keys{})
	if got := second.stats; got.Audited != 0 || got.CacheHits != 9 || len(second.pending) != 0 {
		t.Fatalf("second pass = %+v, pending %d; every exit is fresh", got, len(second.pending))
	}
	if due := service.ipAudit.dueNodes(leaves, 24*time.Hour, service.now()); len(due) != 0 {
		t.Fatalf("due right after a pass = %v", due)
	}
}

func TestAutoPassQueuesNewExitsBeforeMovedThenExpired(t *testing.T) {
	pass := newAutoPass(nil, map[string]store.ClientIPAuditRecord{}, time.Hour, time.Now())
	for ip, priority := range map[string]int{"expired": exitExpired, "moved": exitChanged, "new": exitNew} {
		pass.exits[ip] = &exitEntry{nodes: []string{ip}, state: exitQueued}
		pass.queue[priority] = append(pass.queue[priority], ip)
	}
	pass.traces = []string{"trace-me"}
	order := []string{}
	for range 4 {
		job, ok := pass.next(context.Background())
		if !ok {
			t.Fatal("ran out of jobs")
		}
		order = append(order, job.ip+job.node)
		pass.done()
	}
	if want := []string{"new", "moved", "expired", "trace-me"}; strconv.Quote(joinNames(order)) != strconv.Quote(joinNames(want)) {
		t.Fatalf("order = %v, want %v", order, want)
	}
	if _, ok := pass.next(context.Background()); ok {
		t.Fatal("an empty pass with nothing running must end")
	}
}

func joinNames(names []string) string {
	out := ""
	for _, name := range names {
		out += name + ","
	}
	return out
}

func TestAutoAuditWaitsForLatencyTests(t *testing.T) {
	service, _, database := newTestService(t)
	service.ipAudit = newIPAuditRunner(testAuditor(), database)
	quiet := autoQuiet
	autoQuiet = 50 * time.Millisecond
	t.Cleanup(func() { autoQuiet = quiet })
	release := service.userTest()
	if reason := service.autoPauseReason(); reason != PausedLatencyTest {
		t.Fatalf("reason = %q", reason)
	}
	waited := make(chan time.Time, 1)
	go func() {
		_ = service.waitIdle(context.Background())
		waited <- time.Now()
	}()
	time.Sleep(100 * time.Millisecond)
	ended := time.Now()
	release()
	select {
	case at := <-waited:
		if at.Sub(ended) < autoQuiet {
			t.Fatalf("resumed %v after the test, want at least %v", at.Sub(ended), autoQuiet)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the audit never resumed after the test")
	}
}

func TestClassGroupsComposeAndRebuildOnlyOnChange(t *testing.T) {
	service, dataplane, database := newTestService(t)
	service.ipAudit = newIPAuditRunner(testAuditor(), database)
	ctx := context.Background()
	view, err := service.CreateProfile(ctx, CreateProfileRequest{Name: "p", Type: "local",
		Content: "proxies:\n  - {name: 'HK', type: socks5, server: 127.0.0.1, port: 1}\n  - {name: 'JP', type: socks5, server: 127.0.0.1, port: 2}\n" +
			"proxy-groups:\n  - {name: 已污染, type: select, proxies: [HK]}\nrules:\n  - MATCH,DIRECT\n"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.ActivateProfile(ctx, view.ID, nil); err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC()
	records := []store.ClientIPAuditRecord{
		{Node: "HK", ExitIP: "203.0.113.1", Type: "residential", Grade: "A", Score: 95, Tags: []string{"claude", "gemini", "netflix", "openai"}, CheckedAt: at},
		{Node: "JP", ExitIP: "203.0.113.2", Type: "datacenter", Grade: "B", Score: 85, CheckedAt: at},
		{Node: "gone", ExitIP: "203.0.113.3", Type: "datacenter", Grade: "A", Score: 99, CheckedAt: at},
	}
	if err := database.PutClientIPAudits(ctx, records); err != nil {
		t.Fatal(err)
	}
	service.ipAudit.classesDirty.Store(true)
	service.rebuildClassGroups(ctx)
	document, err := service.ClientDocument(ctx)
	if err != nil {
		t.Fatal(err)
	}
	groups := map[string]map[string]any{}
	for _, entry := range asList(document.Config["proxy-groups"]) {
		groups[itemName(entry)] = entry.(map[string]any)
	}
	want := map[string][]any{"住宅干净": {"HK"}, "机房干净": {"JP"}, "AI 可用": {"HK"}, "流媒体可用": {"HK"}}
	for name, members := range want {
		if got := groups[name]["proxies"]; strconv.Quote(toText(got)) != strconv.Quote(toText(members)) {
			t.Fatalf("%s = %v, want %v (a node the profile lacks is left out)", name, got, members)
		}
	}
	if groups["已污染"]["proxies"].([]any)[0] != "HK" {
		t.Fatal("a profile group of the same name stays the profile's")
	}
	classes, _ := service.IPAuditClasses(ctx)
	if len(classes) != len(ipaudit.Classes) || classes[1].Count != 2 {
		t.Fatalf("classes = %+v", classes)
	}
	applies := dataplane.applies
	service.ipAudit.classesDirty.Store(true)
	service.rebuildClassGroups(ctx)
	if dataplane.applies != applies {
		t.Fatal("unchanged members must not apply again")
	}
}

func toText(value any) string {
	out := ""
	for _, item := range asList(value) {
		out += item.(string) + ","
	}
	return out
}

func TestAddClassGroupsGuardsEmptyAndProviderMembers(t *testing.T) {
	config := map[string]any{"proxies": []any{}, "proxy-providers": map[string]any{"sub": map[string]any{}}}
	addClassGroups(config, []classGroup{{name: "空"}, {name: "订阅", members: []string{"a.b (1)"}}})
	groups := asList(config["proxy-groups"])
	if empty := groups[0].(map[string]any); asList(empty["proxies"])[0] != "REJECT" {
		t.Fatalf("an empty class must hold only REJECT: %v", empty)
	}
	if provided := groups[1].(map[string]any); provided["include-all-providers"] != true || provided["filter"] != `^(?:a\.b \(1\))$` {
		t.Fatalf("provider members = %v", provided)
	}
}

func TestSetIPAutoAuditValidatesAndPersists(t *testing.T) {
	service, _, database := newTestService(t)
	service.ipAudit = newIPAuditRunner(testAuditor(), database)
	ctx := context.Background()
	status, err := service.IPAutoAudit(ctx)
	if err != nil || !status.Auto || status.EveryHours != DefaultIPAuditHours || status.Slots != IPAuditSlots {
		t.Fatalf("default = %+v, %v", status, err)
	}
	off, hours := false, 6
	if status, err = service.SetIPAutoAudit(ctx, IPAutoUpdate{Auto: &off, EveryHours: &hours}); err != nil || status.Auto || status.EveryHours != 6 {
		t.Fatalf("set = %+v, %v", status, err)
	}
	bad := 0
	if _, err := service.SetIPAutoAudit(ctx, IPAutoUpdate{EveryHours: &bad}); err == nil {
		t.Fatal("everyHours 0 must be refused")
	}
}

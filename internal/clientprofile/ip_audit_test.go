package clientprofile

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/HengXin666/hx-pxy/internal/ipaudit"
)

// exitByNode is a forward proxy that answers as the exit of whichever node
// the probe group selects: a trace with that node's IP and a guest page
// that passes for "香港 01" and is blocked for the others
func exitByNode(t *testing.T, dataplane *fakeDataplane, release <-chan struct{}) int {
	t.Helper()
	exits := map[string]string{"香港 01": "203.0.113.1", "日本 01": "203.0.113.2", "美国 01": "203.0.113.3"}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if release != nil {
			<-release
		}
		dataplane.mu.Lock()
		node := dataplane.selections[ProbeGroup]
		dataplane.mu.Unlock()
		switch request.URL.Path {
		case "/trace":
			_, _ = writer.Write([]byte("ip=" + exits[node] + "\nloc=HK\n"))
		case "/guest":
			if node != "香港 01" {
				writer.WriteHeader(http.StatusForbidden)
				_, _ = writer.Write([]byte("blocked by network security"))
				return
			}
			_, _ = writer.Write([]byte("ok"))
		}
	}))
	t.Cleanup(server.Close)
	_, port, _ := net.SplitHostPort(server.Listener.Addr().String())
	value, _ := strconv.Atoi(port)
	return value
}

func testAuditor() *ipaudit.Auditor {
	guest := ipaudit.Source{Name: "guest", Phase: 1, Collect: func(ctx context.Context, env ipaudit.Env, out *ipaudit.Notes) error {
		answer, err := env.Fetch.Get(ctx, ipaudit.Request{URL: "http://probe.test/guest"})
		if err != nil {
			return err
		}
		out.At("http://probe.test/guest")
		if answer.Status == http.StatusOK {
			out.Good(ipaudit.AxisLive, "", ipaudit.CheckGuest, "pass", "游客可打开")
			return nil
		}
		out.Bad(ipaudit.AxisLive, "", ipaudit.CheckGuest, "blocked", 50, "被拦截")
		return nil
	}}
	auditor := ipaudit.NewAuditor()
	auditor.Sources, auditor.TraceURL = []ipaudit.Source{guest}, "http://probe.test/trace"
	return auditor
}

func waitRun(t *testing.T, service *Service, id string) IPAuditRun {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		run, err := service.IPAuditRun(id)
		if err != nil {
			t.Fatal(err)
		}
		if run.State != "running" {
			return run
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("run did not finish")
	return IPAuditRun{}
}

func TestIPAuditBatchThroughProbeStoresTaggedReports(t *testing.T) {
	service, dataplane, database := newTestService(t)
	service.ipAudit = newIPAuditRunner(testAuditor(), database)
	dataplane.groups = probeGroups()
	setProbePort(t, service, exitByNode(t, dataplane, nil))

	run, err := service.StartIPAudit(context.Background(), IPAuditRequest{Group: "节点选择", Proxies: []string{"日本 01", "DIRECT"}})
	if err != nil {
		t.Fatal(err)
	}
	if run.Total != 3 {
		t.Fatalf("targets = %+v; want the group's three leaves, deduplicated, without DIRECT", run.Nodes)
	}
	run = waitRun(t, service, run.ID)
	if run.State != "done" || run.Done != 3 {
		t.Fatalf("run = %+v", run)
	}
	report, err := service.IPAuditReport(context.Background(), "日本 01")
	if err != nil || report.IP != "203.0.113.2" || report.Quality.Grade != ipaudit.GradeF {
		t.Fatalf("report = %+v, %v; each node must be audited through its own exit", report, err)
	}
	if report.Findings[0].URL != "http://probe.test/guest" || report.Findings[0].At.IsZero() {
		t.Fatalf("finding = %+v", report.Findings[0])
	}
	failing, err := service.IPAudits(context.Background(), string(ipaudit.GradeTag(ipaudit.GradeF)), "")
	if err != nil || len(failing) != 2 {
		t.Fatalf("grade-f nodes = %+v, %v", failing, err)
	}
	all, _ := service.IPAudits(context.Background(), "", "")
	if len(all) != 3 {
		t.Fatalf("all = %+v", all)
	}
}

func TestIPAuditOneRunAtATimeAndCancel(t *testing.T) {
	service, dataplane, database := newTestService(t)
	service.ipAudit = newIPAuditRunner(testAuditor(), database)
	dataplane.groups = probeGroups()
	release := make(chan struct{})
	setProbePort(t, service, exitByNode(t, dataplane, release))
	var once sync.Once
	t.Cleanup(func() { once.Do(func() { close(release) }) })

	run, err := service.StartIPAudit(context.Background(), IPAuditRequest{Group: "节点选择"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.StartIPAudit(context.Background(), IPAuditRequest{Proxies: []string{"美国 01"}}); !errors.Is(err, ErrIPAuditBusy) {
		t.Fatalf("second start = %v", err)
	}
	go func() {
		time.Sleep(50 * time.Millisecond)
		once.Do(func() { close(release) })
	}()
	canceled, err := service.CancelIPAudit(run.ID)
	if err != nil || canceled.State != "canceled" || canceled.Done == canceled.Total {
		t.Fatalf("canceled = %+v, %v", canceled, err)
	}
}

func TestIPAuditKeysAreWriteOnly(t *testing.T) {
	service, _, database := newTestService(t)
	state, err := service.SetIPAuditKeys(context.Background(), IPAuditKeysUpdate{Keys: ipaudit.Keys{AbuseIPDB: " owner-key-one ", IPData: "owner-key-two"}})
	if err != nil || !state["abuseipdb"] || !state["ipdata"] || state["ipinfo"] || state["ipqualityscore"] {
		t.Fatalf("state = %v, %v", state, err)
	}
	raw, _ := database.GetMetadata(context.Background(), ipAuditKeysMetadataKey)
	// a long value: a two-letter one shows up in base64 by chance
	if raw == "" || strings.Contains(raw, "owner-key") {
		t.Fatal("keys must be sealed at rest")
	}
	keys, _ := service.ipAuditKeys(context.Background())
	if keys.AbuseIPDB != "owner-key-one" || keys.IPData != "owner-key-two" {
		t.Fatalf("keys = %+v", keys)
	}
	state, err = service.SetIPAuditKeys(context.Background(), IPAuditKeysUpdate{Clear: []string{"abuseipdb"}})
	if err != nil || state["abuseipdb"] {
		t.Fatalf("after clear = %v, %v", state, err)
	}
	if _, err := service.SetIPAuditKeys(context.Background(), IPAuditKeysUpdate{Clear: []string{"nope"}}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unknown key = %v", err)
	}
}

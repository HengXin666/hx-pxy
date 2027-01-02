package clientprofile

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"testing"
	"time"
)

func switchGroups() []Group {
	return []Group{{Name: "节点选择", Type: "select", Now: "a", All: []GroupMember{{Name: "a"}, {Name: "b"}}}}
}

func TestSelectGroupClosesConnectionsOnlyWhenTheMemberChanges(t *testing.T) {
	service, dataplane, _ := newTestService(t)
	ctx := context.Background()
	dataplane.groups = switchGroups()
	if _, err := service.SelectGroup(ctx, "节点选择", "b", nil); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(dataplane.closedVia, []string{"a→节点选择"}) {
		t.Fatalf("closed via %v after a switch, want the left member a of the group", dataplane.closedVia)
	}
	if _, err := service.SelectGroup(ctx, "节点选择", "b", nil); err != nil {
		t.Fatal(err)
	}
	if len(dataplane.closedVia) != 1 {
		t.Fatalf("selecting the current member again closed connections: %v", dataplane.closedVia)
	}
	if err := service.SetCloseOnSwitch(ctx, false, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := service.SelectGroup(ctx, "节点选择", "a", nil); err != nil {
		t.Fatal(err)
	}
	if len(dataplane.closedVia) != 1 {
		t.Fatalf("switch with closeOnSwitch off closed connections: %v", dataplane.closedVia)
	}
}

func TestRestoredSelectionsAndTheProbeCloseNothing(t *testing.T) {
	service, dataplane, _ := newTestService(t)
	ctx := context.Background()
	content := "proxies: []\nproxy-groups:\n  - {name: 选择, type: select, proxies: [DIRECT, REJECT]}\nrules: [MATCH,选择]\n"
	profile := createLocal(t, service, "a", content)
	if err := service.ActivateProfile(ctx, profile.ID, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := service.SelectGroup(ctx, "选择", "REJECT", nil); err != nil {
		t.Fatal(err)
	}
	closed := len(dataplane.closedVia)
	if err := service.SetMode(ctx, ModeGlobal, nil); err != nil { // re-applies and restores 选择 = REJECT
		t.Fatal(err)
	}
	if len(dataplane.closedVia) != closed {
		t.Fatalf("restoring selections after an apply closed connections: %v", dataplane.closedVia)
	}
}

func TestCloseOnSwitchDefaultsOnForOlderSettings(t *testing.T) {
	service, _, database := newTestService(t)
	ctx := context.Background()
	if err := database.SetMetadata(ctx, SettingsMetadataKey, `{"mode":"global","ports":{"mixed":7897}}`); err != nil {
		t.Fatal(err)
	}
	settings, err := service.Settings(ctx)
	if err != nil || !settings.CloseOnSwitch || settings.Mode != ModeGlobal {
		t.Fatalf("settings = %+v, %v; a document without closeOnSwitch reads true", settings, err)
	}
	revision := service.Revision()
	if err := service.SetCloseOnSwitch(ctx, false, nil); err != nil {
		t.Fatal(err)
	}
	status, err := service.Status(ctx)
	if err != nil || status.CloseOnSwitch || status.Revision != revision+1 {
		t.Fatalf("status = %+v, %v", status, err)
	}
	stale := revision
	if err := service.SetCloseOnSwitch(ctx, true, &stale); !errors.Is(err, ErrRevisionConflict) {
		t.Fatalf("stale If-Match: %v", err)
	}
}

func TestDiagnoseTarget(t *testing.T) {
	for raw, want := range map[string]string{
		"":                       "https://www.google.com",
		"example.com/a":          "https://example.com/a",
		"http://127.0.0.1:8080/": "http://127.0.0.1:8080/",
	} {
		if got, _, err := diagnoseTarget(raw); err != nil || got != want {
			t.Fatalf("diagnoseTarget(%q) = %q, %v; want %q", raw, got, err, want)
		}
	}
	for _, raw := range []string{"ftp://example.com", "https://", "http://[::1"} {
		if _, _, err := diagnoseTarget(raw); !errors.Is(err, ErrInvalid) {
			t.Fatalf("diagnoseTarget(%q) = %v, want invalid", raw, err)
		}
	}
}

func TestFindDiagnoseConnection(t *testing.T) {
	now := time.Now()
	items := []Connection{
		{ID: "user", Host: "example.com", Inbound: "DEFAULT-MIXED", Source: "127.0.0.1:40000", Start: now},
		{ID: "old", Host: "example.com", Inbound: DiagnoseListener, Source: "127.0.0.1:40001", Start: now.Add(-time.Second)},
		{ID: "new", Host: "Example.com", Inbound: DiagnoseListener, Source: "127.0.0.1:40002", Start: now},
	}
	if found, ok := findDiagnoseConnection(items, "127.0.0.1:40001", "example.com"); !ok || found.ID != "old" {
		t.Fatalf("by source = %+v %v", found, ok)
	}
	if found, ok := findDiagnoseConnection(items, "127.0.0.1:1", "example.com"); !ok || found.ID != "new" {
		t.Fatalf("fallback = %+v %v, want the newest diagnosis connection to the host", found, ok)
	}
	if _, ok := findDiagnoseConnection(items, "", "other.example"); ok {
		t.Fatal("matched a connection to another host")
	}
}

// forwardProxy is a plain HTTP proxy for http:// targets, standing in for
// the diagnosis listener.
func forwardProxy(t *testing.T) int {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		outbound, err := http.NewRequestWithContext(request.Context(), request.Method, request.URL.String(), nil)
		if err != nil {
			http.Error(writer, err.Error(), http.StatusBadGateway)
			return
		}
		response, err := http.DefaultTransport.RoundTrip(outbound)
		if err != nil {
			http.Error(writer, err.Error(), http.StatusBadGateway)
			return
		}
		defer response.Body.Close()
		writer.WriteHeader(response.StatusCode)
		_, _ = io.Copy(writer, response.Body)
	}))
	t.Cleanup(server.Close)
	_, port, _ := net.SplitHostPort(server.Listener.Addr().String())
	number, _ := strconv.Atoi(port)
	return number
}

func TestDiagnoseThroughTheListener(t *testing.T) {
	service, dataplane, _ := newTestService(t)
	ctx := context.Background()
	target := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		_, _ = writer.Write([]byte("hello"))
	}))
	defer target.Close()
	proxyPort := forwardProxy(t)
	if err := service.updateSettings(ctx, nil, func(settings *Settings) error {
		settings.Ports.Mixed, settings.Ports.Diagnose = proxyPort, proxyPort
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	dataplane.connections = []Connection{{ID: "d", Host: "127.0.0.1", Inbound: DiagnoseListener, Rule: "MATCH",
		Chains: []string{"hk01", "节点选择"}, Start: time.Now()}}

	result, err := service.Diagnose(ctx, DiagnoseRequest{URL: target.URL + "/x"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != http.StatusOK || result.Node != "hk01" || result.Rule != "MATCH" || result.Verdict != VerdictOK {
		t.Fatalf("result = %+v", result)
	}
	names := make([]string, 0, len(result.Stages))
	for _, stage := range result.Stages {
		names = append(names, stage.Name)
	}
	want := []string{StageController, StageDNS, StageLocal, StageFirstByte, StageRequest, StageNode204, StageNodeTarget, StageDirect}
	if !slices.Equal(names, want) {
		t.Fatalf("stages = %v, want %v", names, want)
	}
	if dns := result.Stages[1]; !dns.Skipped || !dns.OK {
		t.Fatalf("an IP host needs no DNS: %+v", dns)
	}

	dataplane.connections[0].Chains = []string{"REJECT"}
	result, err = service.Diagnose(ctx, DiagnoseRequest{URL: target.URL})
	if err != nil || result.Verdict != VerdictBlockedByRule {
		t.Fatalf("REJECT exit = %+v, %v", result, err)
	}
	if node := result.Stages[5]; node.Name != StageNode204 || !node.Skipped {
		t.Fatalf("a REJECT exit has no node to test: %+v", node)
	}
}

func TestDiagnoseRunsOneAtATime(t *testing.T) {
	service, _, _ := newTestService(t)
	service.diagMu.Lock()
	defer service.diagMu.Unlock()
	if _, err := service.Diagnose(context.Background(), DiagnoseRequest{}); !errors.Is(err, ErrDiagnoseBusy) {
		t.Fatalf("second diagnosis: %v, want busy", err)
	}
}

func TestDiagnoseVerdict(t *testing.T) {
	healthy := diagnoseFacts{ControllerOK: true, ControllerMs: 2, DNSOK: true, DNSMs: 20, LocalOK: true, LocalMs: 1,
		ConnectMs: 2, RequestOK: true, TTFBMs: 400, Exit: "hk01", NodeTested: true, Node204Ms: 200, NodeTargetMs: 300,
		DirectTested: true, DirectMs: 250}
	with := func(change func(*diagnoseFacts)) diagnoseFacts {
		facts := healthy
		change(&facts)
		return facts
	}
	cases := []struct {
		name  string
		facts diagnoseFacts
		want  string
	}{
		{"healthy", healthy, VerdictOK},
		{"direct blocked, node fine", with(func(f *diagnoseFacts) { f.DirectMs = 0 }), VerdictOK},
		{"reject", with(func(f *diagnoseFacts) { f.Exit = "REJECT-DROP" }), VerdictBlockedByRule},
		{"controller down", with(func(f *diagnoseFacts) { f.ControllerOK, f.ControllerMs = false, 0 }), VerdictLocalSlow},
		{"controller slow", with(func(f *diagnoseFacts) { f.ControllerMs = ControllerSlowMs + 1 }), VerdictLocalSlow},
		{"mixed port closed", with(func(f *diagnoseFacts) { f.LocalOK, f.LocalMs = false, 0 }), VerdictLocalSlow},
		{"mixed port slow", with(func(f *diagnoseFacts) { f.LocalMs = LocalSlowMs + 1 }), VerdictLocalSlow},
		{"mixed port off", with(func(f *diagnoseFacts) { f.LocalOK, f.LocalSkipped, f.LocalMs = true, true, 0 }), VerdictOK},
		{"connect slow", with(func(f *diagnoseFacts) { f.ConnectMs = ConnectSlowMs + 1 }), VerdictLocalSlow},
		{"dns fails", with(func(f *diagnoseFacts) { f.DNSOK, f.DNSMs = false, 3000 }), VerdictDNSSlow},
		{"dns slow", with(func(f *diagnoseFacts) { f.DNSMs = DNSSlowMs + 1 }), VerdictDNSSlow},
		{"ip host", with(func(f *diagnoseFacts) { f.DNSOK, f.DNSSkipped, f.DNSMs = true, true, 0 }), VerdictOK},
		{"node down", with(func(f *diagnoseFacts) { f.Node204Ms, f.NodeTargetMs = 0, 0 }), VerdictNodeDown},
		{"node slow", with(func(f *diagnoseFacts) { f.Node204Ms = Node204SlowMs + 1 }), VerdictNodeSlow},
		{"node to target slow", with(func(f *diagnoseFacts) { f.NodeTargetMs, f.DirectMs = 1400, 200 }), VerdictNodeSlow},
		{"node a bit slower than direct", with(func(f *diagnoseFacts) { f.NodeTargetMs, f.DirectMs = 600, 200 }), VerdictOK},
		{"target slow both ways", with(func(f *diagnoseFacts) { f.NodeTargetMs, f.DirectMs = 2500, 2000 }), VerdictTargetSlow},
		{"target down both ways", with(func(f *diagnoseFacts) { f.NodeTargetMs, f.DirectMs = 0, 0 }), VerdictTargetSlow},
		{"target slow through node", with(func(f *diagnoseFacts) { f.NodeTargetMs, f.DirectMs = 1600, 0 }), VerdictTargetSlow},
		{"direct exit, target slow", with(func(f *diagnoseFacts) { f.Exit, f.NodeTested, f.DirectMs = "DIRECT", false, 2000 }), VerdictTargetSlow},
		{"direct exit, fine", with(func(f *diagnoseFacts) { f.Exit, f.NodeTested = "DIRECT", false }), VerdictOK},
		{"request failed", with(func(f *diagnoseFacts) { f.RequestOK = false }), VerdictTargetSlow},
		{"exit dial failed", with(func(f *diagnoseFacts) { f.RequestOK, f.DialError = false, "EOF" }), VerdictNodeDown},
		{"exit dial failed, dns too", with(func(f *diagnoseFacts) { f.RequestOK, f.DialError, f.DNSOK = false, "EOF", false }), VerdictNodeDown},
		{"exit dial failed, retried fine", with(func(f *diagnoseFacts) { f.DialError = "EOF" }), VerdictOK},
		{"node 204 failed, request failed", with(func(f *diagnoseFacts) { f.RequestOK, f.Node204Ms, f.NodeTargetMs = false, 0, 0 }), VerdictNodeDown},
		{"direct dial failed", with(func(f *diagnoseFacts) {
			f.Exit, f.NodeTested, f.RequestOK, f.DialError = "DIRECT", false, false, "connection refused"
		}), VerdictTargetSlow},
		{"direct dial failed, dns failed", with(func(f *diagnoseFacts) {
			f.Exit, f.NodeTested, f.RequestOK, f.DialError, f.DNSOK = "DIRECT", false, false, "no such host", false
		}), VerdictDNSSlow},
		{"reject beats a dial error", with(func(f *diagnoseFacts) { f.Exit, f.RequestOK, f.DialError = "REJECT", false, "x" }), VerdictBlockedByRule},
		{"slow first byte", with(func(f *diagnoseFacts) { f.TTFBMs = TTFBSlowMs + 1 }), VerdictTargetSlow},
	}
	for _, test := range cases {
		verdict, summary := diagnoseVerdict(test.facts)
		if verdict != test.want || summary == "" {
			t.Errorf("%s: verdict %q (%s), want %q", test.name, verdict, summary, test.want)
		}
	}
}

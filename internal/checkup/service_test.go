package checkup

import (
	"context"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
	"github.com/HengXin666/hx-pxy/internal/dataplane/mihomo"
	"github.com/HengXin666/hx-pxy/internal/subscription"
)

type fakeClient struct {
	status    clientprofile.Status
	statusErr error
	block     chan struct{} // Status waits on it, ignoring ctx
	delays    map[string]int
	exit      string
}

func (f *fakeClient) Status(context.Context) (clientprofile.Status, error) {
	if f.block != nil {
		<-f.block
	}
	return f.status, f.statusErr
}

func (f *fakeClient) ListProfiles(context.Context) (clientprofile.ProfileList, error) {
	return clientprofile.ProfileList{Active: "p1", Items: []clientprofile.ProfileView{
		{ID: "p1", Name: "机场", LastError: "fetch https://sub.example.com/api?token=abcdef: 403"}}}, nil
}

func (f *fakeClient) ExplainRoute(context.Context, clientprofile.ExplainRequest) (clientprofile.RouteExplanation, error) {
	return clientprofile.RouteExplanation{Host: "www.google.com", Exit: f.exit, Rule: &clientprofile.RouteRule{Type: "MATCH"},
		Chain: []clientprofile.RouteHop{{Name: "节点选择", Now: f.exit}}}, nil
}

func (f *fakeClient) ProxyDelay(_ context.Context, proxy string, _ clientprofile.DelayRequest) (int, error) {
	return f.delays[proxy], nil
}

func (f *fakeClient) ProxyDelays(_ context.Context, request clientprofile.DelayBatchRequest, each func(clientprofile.DelayBatchResult) error) error {
	for _, name := range request.Names {
		if err := each(clientprofile.DelayBatchResult{Name: name, Delay: f.delays[name]}); err != nil {
			return err
		}
	}
	return nil
}

func (f *fakeClient) Groups(context.Context) ([]clientprofile.Group, error) {
	return []clientprofile.Group{{Name: "节点选择", Type: "select", Now: f.exit, All: []clientprofile.GroupMember{
		{Name: f.exit, Type: "shadowsocks"}, {Name: "剩余流量：12 GB", Type: "shadowsocks"}, {Name: "日本01", Type: "shadowsocks"}}}}, nil
}

type fakeDataplane struct{}

func (fakeDataplane) Status() mihomo.Status {
	return mihomo.Status{Available: true, Running: true, PID: 42, Version: "v1.19"}
}
func (fakeDataplane) WithheldByReason() map[string]int { return map[string]int{} }

type fakeSubscriptions struct{}

func (fakeSubscriptions) List(context.Context, int, int) ([]subscription.Subscription, error) {
	return []subscription.Subscription{{Name: "主力", Enabled: true, ConsecutiveFailures: 2,
		LastFailure: &subscription.Failure{Code: "http_403"}}}, nil
}

type fakeHost struct{ route string }

func (fakeHost) Processes() ([]Process, error) { return []Process{{PID: 42, Comm: "mihomo"}}, nil }
func (h fakeHost) RouteDevice(context.Context) (string, error) {
	if h.route == "" {
		return "", errors.New("no route")
	}
	return h.route, nil
}
func (fakeHost) Nameservers() ([]string, error)                   { return []string{"127.0.0.53"}, nil }
func (fakeHost) RemoteUnits() ([]string, error)                   { return nil, nil }
func (fakeHost) ClockSkew(context.Context) (time.Duration, error) { return 2 * time.Second, nil }
func (fakeHost) Resolve(context.Context, string) ([]netip.Addr, error) {
	return []netip.Addr{netip.MustParseAddr("198.18.0.9")}, nil
}

func newTestService(client *fakeClient) *Service {
	service := NewService(Sources{Daemon: DaemonFacts{Version: "test", Profile: "client"}, Client: client,
		Dataplane: fakeDataplane{}, Subscriptions: fakeSubscriptions{}, Host: fakeHost{route: ManagedTUNDevice}})
	service.homeDir = "/home/hx"
	return service
}

func TestRunGathersEveryLayer(t *testing.T) {
	client := &fakeClient{exit: "香港01", delays: map[string]int{"DIRECT": 50, "香港01": 90}}
	client.status.SystemProxy = clientprofile.SystemProxyStatus{Enabled: true, Applied: true, Desktop: "kde"}
	report, err := newTestService(client).Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got := statuses(report)
	if got[CheckSubscriptions] != StatusWarn || got[CheckDirect] != StatusPass || got[CheckProxy] != StatusPass || got[CheckDNS] != StatusPass {
		t.Fatalf("statuses = %v (%s)", got, report.Summary)
	}
	for _, check := range report.Checks {
		if strings.Contains(check.Detail, "token=abcdef") || strings.Contains(check.Detail, "/api") {
			t.Fatalf("%s leaks the subscription URL: %q", check.ID, check.Detail)
		}
		if check.Repairable {
			t.Fatalf("%s repairable with no repairer registered", check.ID)
		}
	}
}

func TestRunBoundsASlowLayer(t *testing.T) {
	client := &fakeClient{block: make(chan struct{}), delays: map[string]int{"DIRECT": 50}, exit: "DIRECT"}
	defer close(client.block)
	service := newTestService(client)
	service.budget = 200 * time.Millisecond
	started := time.Now()
	report, err := service.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("checkup took %s past its budget", elapsed)
	}
	if got := statuses(report); got[CheckSystemProxy] != StatusWarn || got[CheckDirect] != StatusPass {
		t.Fatalf("statuses = %v, want the stuck status read as a warning and the rest answered", got)
	}
}

func TestRunOneAtATime(t *testing.T) {
	service := newTestService(&fakeClient{})
	service.mu.Lock()
	defer service.mu.Unlock()
	if _, err := service.Run(context.Background()); !errors.Is(err, ErrBusy) {
		t.Fatalf("second run err = %v, want ErrBusy", err)
	}
}

func TestRepairRegistry(t *testing.T) {
	client := &fakeClient{delays: map[string]int{"DIRECT": 50, "香港01": 90}, exit: "香港01"}
	client.status.Dataplane.LastApplyError = "proxy group 节点选择: unknown member"
	service := newTestService(client)
	if _, err := service.Repair(context.Background(), ActionApplyConfig); !errors.Is(err, ErrUnknownAction) {
		t.Fatalf("unregistered repair err = %v", err)
	}
	ran := false
	service.Repairs().Register(ActionApplyConfig, func(context.Context) error {
		ran = true
		client.status.Dataplane.LastApplyError = ""
		return nil
	})
	before, _ := service.Run(context.Background())
	for _, check := range before.Checks {
		if check.ID == CheckConfig && (!check.Repairable || check.Status != StatusFail) {
			t.Fatalf("config check = %+v, want a repairable failure", check)
		}
	}
	result, err := service.Repair(context.Background(), ActionApplyConfig)
	if err != nil || !ran || !result.OK || statuses(result.Report)[CheckConfig] != StatusPass {
		t.Fatalf("repair = %+v, %v (ran %v)", result, err, ran)
	}
	service.Repairs().Register(ActionRefreshSources, func(context.Context) error { return errors.New("denied in /home/hx/x") })
	result, err = service.Repair(context.Background(), ActionRefreshSources)
	if err != nil || result.OK || result.Error != "denied in ~/x" {
		t.Fatalf("failing repair = %+v, %v", result, err)
	}
	if got := service.Repairs().Actions(); len(got) != 2 {
		t.Fatalf("actions = %v", got)
	}
}

// A dead system proxy is the client's to open in the environment repair
// preview: repairable once offered, never run by the daemon.
func TestOfferedClientAction(t *testing.T) {
	client := &fakeClient{delays: map[string]int{"DIRECT": 50, "香港01": 90}, exit: "香港01"}
	client.status.SystemProxy = clientprofile.SystemProxyStatus{Enabled: true, Desktop: "kde"}
	service := newTestService(client)
	check := func() Check {
		report, _ := service.Run(context.Background())
		for _, c := range report.Checks {
			if c.ID == CheckSystemProxy {
				return c
			}
		}
		t.Fatal("no system proxy check")
		return Check{}
	}
	if c := check(); c.Status != StatusFail || c.Action != ActionOpenEnvFix || c.Repairable {
		t.Fatalf("before offer: %+v", c)
	}
	service.Repairs().Offer(ActionOpenEnvFix)
	if c := check(); !c.Repairable {
		t.Fatalf("after offer: %+v", c)
	}
	if _, err := service.Repair(context.Background(), ActionOpenEnvFix); !errors.Is(err, ErrClientAction) {
		t.Fatalf("client action err = %v", err)
	}
	if got := service.Repairs().Actions(); len(got) != 1 || got[0] != ActionOpenEnvFix {
		t.Fatalf("actions = %v", got)
	}
}

func TestSystemHostProcesses(t *testing.T) {
	root := t.TempDir()
	for pid, comm := range map[string]string{"1": "systemd", "42": "mihomo", "77": "hxoad", "self": "x", "9": "cloudflared"} {
		if err := os.MkdirAll(filepath.Join(root, pid), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, pid, "comm"), []byte(comm+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	found, err := SystemHost{ProcRoot: root}.Processes()
	if err != nil || len(found) != 3 {
		t.Fatalf("processes = %v, %v", found, err)
	}
}

func TestParseRouteDevice(t *testing.T) {
	device, err := ParseRouteDevice([]byte("1.1.1.1 via 192.168.1.1 dev hx-pxy-tun table 2022 src 198.18.0.1 uid 1000\n    cache\n"))
	if err != nil || device != "hx-pxy-tun" {
		t.Fatalf("device = %q, %v", device, err)
	}
	if _, err := ParseRouteDevice([]byte("RTNETLINK answers: Network is unreachable")); err == nil {
		t.Fatal("no dev must fail")
	}
}

func TestRedact(t *testing.T) {
	tests := map[string]string{
		"fetch https://sub.example.com/api/v1?token=abc failed": "fetch https://sub.example.com/… failed",
		"https://user:pw@host.example/":                         "https://***@host.example/…",
		"key=hunter2 and more":                                  "key=*** and more",
		"/home/hx/.local/share/hx-pxy/client.token":             "~/.local/share/hx-pxy/client.token",
		"0123456789abcdef0123456789abcdef":                      "***",
		"plain words":                                           "plain words",
	}
	for input, want := range tests {
		if got := Redact(input, "/home/hx"); got != want {
			t.Errorf("Redact(%q) = %q, want %q", input, got, want)
		}
	}
}

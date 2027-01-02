package clientprofile

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
)

func samplerGroups() []Group {
	return []Group{
		{Name: "节点选择", Type: "select", Now: "香港 01", All: []GroupMember{
			{Name: "香港 01", Alive: true, Delay: 300}, {Name: "日本 01", Alive: true, Delay: 80},
			{Name: "美国 01", Alive: false}, {Name: "自动", Alive: true, Delay: 50}}},
		{Name: "自动", Type: "url-test", Now: "日本 01", All: []GroupMember{{Name: "日本 01", Alive: true, Delay: 80}}},
	}
}

func newSamplerService(t *testing.T, size int) (*Service, *atomic.Int64) {
	t.Helper()
	service, dataplane, database := newTestService(t)
	service.speed = newSpeedSampler(database)
	dataplane.groups = samplerGroups()
	service.speedEndpoints = testSpeedEndpoints()
	var served atomic.Int64
	setProbePort(t, service, fakeSpeedProxy(t, size, &served))
	setSampleSettings(t, service, SpeedSampleUpdate{Auto: boolPtr(true)})
	return service, &served
}

func setSampleSettings(t *testing.T, service *Service, update SpeedSampleUpdate) {
	t.Helper()
	if _, err := service.SetSpeedSampler(context.Background(), update); err != nil {
		t.Fatal(err)
	}
}

func TestMultiSpeedTestStoresManualResult(t *testing.T) {
	service, _ := newSamplerService(t, 500_000)
	if _, err := service.TestNodeSpeed(context.Background(), "节点选择", SpeedModeFull); err != nil {
		t.Fatal(err)
	}
	speeds, err := service.NodeSpeeds(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	stored, ok := speeds["香港 01"]
	if !ok || stored.Source != SpeedSourceManual || stored.MedianBytesPerSec <= 0 || stored.Tested != 3 || stored.Failed != 1 {
		t.Fatalf("stored = %+v", speeds)
	}
	history, err := service.SpeedHistory(context.Background(), "香港 01")
	if err != nil || len(history) != 1 || len(history[0].Destinations) != 4 {
		t.Fatalf("history = %+v, %v", history, err)
	}
}

func TestSampleRoundTestsFastestUntestedWithinBudget(t *testing.T) {
	service, _ := newSamplerService(t, 500_000)
	ctx := context.Background()
	if wait := service.sampleRound(ctx); wait <= 0 {
		t.Fatalf("wait = %v", wait)
	}
	speeds, _ := service.NodeSpeeds(ctx)
	if got, ok := speeds["日本 01"]; !ok || got.Source != SpeedSourceAuto || len(speeds) != 1 {
		t.Fatalf("first round stored %+v", speeds)
	}
	service.sampleRound(ctx)
	speeds, _ = service.NodeSpeeds(ctx)
	if _, ok := speeds["香港 01"]; !ok || len(speeds) != 2 {
		t.Fatalf("second round stored %+v", speeds)
	}
	// both fresh and the dead node is never a candidate
	service.sampleRound(ctx)
	if status, _ := service.SpeedSampler(ctx); status.Reason != SampleSkipNoCandidate || status.UsedTodayBytes <= 0 {
		t.Fatalf("status = %+v", status)
	}
}

func TestSampleRoundSkips(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name   string
		update SpeedSampleUpdate
		user   bool
		state  string
		reason string
	}{
		{name: "off", update: SpeedSampleUpdate{Auto: boolPtr(false)}, state: "off"},
		{name: "metered", update: SpeedSampleUpdate{Metered: boolPtr(true)}, state: "waiting", reason: SampleSkipMetered},
		{name: "budget", update: SpeedSampleUpdate{MonthlyMB: intPtr(1)}, state: "waiting", reason: SampleSkipBudget},
		{name: "user test", user: true, state: "waiting", reason: SampleSkipUserTest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			service, served := newSamplerService(t, 500_000)
			setSampleSettings(t, service, tc.update)
			if tc.user {
				end := service.userTest()
				defer end()
			}
			service.sampleRound(ctx)
			status, err := service.SpeedSampler(ctx)
			if err != nil || status.State != tc.state || status.Reason != tc.reason {
				t.Fatalf("status = %+v, %v", status, err)
			}
			if served.Load() != 0 {
				t.Fatalf("downloaded %d bytes while skipping", served.Load())
			}
		})
	}
}

// stallingProxy sends one chunk then holds the body open until the client goes away
func stallingProxy(t *testing.T, started chan<- struct{}) int {
	t.Helper()
	var once atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Length", "100000000")
		_, _ = writer.Write(make([]byte, 1024))
		writer.(http.Flusher).Flush()
		time.Sleep(200 * time.Millisecond) // let the client read the chunk before the test preempts
		if once.CompareAndSwap(false, true) {
			close(started)
		}
		<-request.Context().Done()
	}))
	t.Cleanup(server.Close)
	_, port, _ := net.SplitHostPort(server.Listener.Addr().String())
	value, _ := strconv.Atoi(port)
	return value
}

func TestUserTestPreemptsRunningSample(t *testing.T) {
	service, dataplane, database := newTestService(t)
	service.speed = newSpeedSampler(database)
	dataplane.groups = samplerGroups()
	service.speedEndpoints = testSpeedEndpoints()
	started := make(chan struct{})
	setProbePort(t, service, stallingProxy(t, started))
	finished := make(chan time.Duration, 1)
	go func() { finished <- service.runSample(context.Background(), "日本 01") }()
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("sample never started downloading")
	}
	end := service.userTest()
	release, err := service.acquireProbe()
	if err != nil {
		t.Fatalf("probe still held after preempt: %v", err)
	}
	release()
	end()
	if wait := <-finished; wait != sampleSettle {
		t.Fatalf("wait after preempt = %v", wait)
	}
	if speeds, _ := service.NodeSpeeds(context.Background()); len(speeds) != 0 {
		t.Fatalf("a preempted sample was stored: %+v", speeds)
	}
	// the bytes a cancelled sample read still count against the budget
	status, err := service.SpeedSampler(context.Background())
	if err != nil || status.UsedMonthBytes <= 0 || status.Traffic.AutoMonthBytes <= 0 {
		t.Fatalf("cancelled bytes not counted: %+v, %v", status, err)
	}
}

func boolPtr(value bool) *bool { return &value }

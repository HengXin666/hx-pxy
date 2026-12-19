package clientprofile

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
)

// fakeProbeProxy is an HTTP forward proxy that answers every request itself:
// /204 with no body, anything else with `size` bytes.
func fakeProbeProxy(t *testing.T, size int, hits *atomic.Int32) int {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		hits.Add(1)
		if request.URL.Path == "/204" {
			writer.WriteHeader(http.StatusNoContent)
			return
		}
		writer.Header().Set("Content-Length", strconv.Itoa(size))
		chunk := make([]byte, 32<<10)
		for written := 0; written < size; written += len(chunk) {
			if size-written < len(chunk) {
				chunk = chunk[:size-written]
			}
			if _, err := writer.Write(chunk); err != nil {
				return
			}
		}
	}))
	t.Cleanup(server.Close)
	_, port, _ := net.SplitHostPort(server.Listener.Addr().String())
	value, _ := strconv.Atoi(port)
	return value
}

func setProbePort(t *testing.T, service *Service, port int) {
	t.Helper()
	if err := service.updateSettings(context.Background(), nil, func(settings *Settings) error {
		settings.Ports.Probe = port
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func probeGroups() []Group {
	return []Group{
		{Name: "节点选择", Type: "select", Now: "香港 01", All: []GroupMember{{Name: "香港 01"}, {Name: "日本 01"}, {Name: "美国 01"}}},
		{Name: "自动", Type: "url-test", Now: "日本 01", All: []GroupMember{{Name: "日本 01"}}},
	}
}

func TestRealDelayGoesThroughProbeAndResolvesGroups(t *testing.T) {
	service, dataplane, _ := newTestService(t)
	dataplane.groups = probeGroups()
	var hits atomic.Int32
	setProbePort(t, service, fakeProbeProxy(t, 0, &hits))
	result, err := service.RealDelay(context.Background(), "节点选择", DelayRequest{URL: "http://probe.test/204", TimeoutMs: 3000})
	if err != nil {
		t.Fatal(err)
	}
	if result.Node != "香港 01" || result.Delay <= 0 || result.Cold <= 0 || result.Error != "" {
		t.Fatalf("result = %+v", result)
	}
	if hits.Load() != 2 || dataplane.selections[ProbeGroup] != "香港 01" {
		t.Fatalf("hits=%d probe selection=%q", hits.Load(), dataplane.selections[ProbeGroup])
	}
}

func TestSpeedTestCapsAndReports(t *testing.T) {
	service, dataplane, _ := newTestService(t)
	dataplane.groups = probeGroups()
	var hits atomic.Int32
	setProbePort(t, service, fakeProbeProxy(t, 3_000_000, &hits))
	var node string
	result, err := service.SpeedTest(context.Background(),
		SpeedTestRequest{Proxy: "日本 01", URL: "http://probe.test/blob", MaxBytes: 1_000_000},
		func(started SpeedTestStart) { node = started.Node }, nil)
	if err != nil {
		t.Fatal(err)
	}
	if node != "日本 01" || result.Reason != "size_cap" || result.Bytes < 1_000_000 || result.AvgBytesPerSec <= 0 {
		t.Fatalf("result = %+v node=%q", result, node)
	}
	full, err := service.SpeedTest(context.Background(), SpeedTestRequest{Proxy: "日本 01", URL: "http://probe.test/blob"}, nil, nil)
	if err != nil || full.Reason != "complete" || full.Bytes != 3_000_000 {
		t.Fatalf("full = %+v, %v", full, err)
	}
	if _, err := service.SpeedTest(context.Background(), SpeedTestRequest{Proxy: "日本 01", URL: "ftp://x"}, nil, nil); !errors.Is(err, ErrInvalid) {
		t.Fatalf("ftp url: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := service.SpeedTest(ctx, SpeedTestRequest{Proxy: "日本 01", URL: "http://probe.test/blob"}, nil, nil); err == nil {
		t.Fatal("a canceled test must fail")
	}
}

func TestProbeIsExclusive(t *testing.T) {
	service, _, _ := newTestService(t)
	release, err := service.acquireProbe()
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if _, err := service.RealDelay(context.Background(), "x", DelayRequest{}); !errors.Is(err, ErrProbeBusy) {
		t.Fatalf("second probe: %v", err)
	}
}

func TestBestOfGroupSelectsFastestAlive(t *testing.T) {
	service, dataplane, _ := newTestService(t)
	dataplane.groups = probeGroups()
	dataplane.delays = map[string]int{"香港 01": 300, "日本 01": 0, "美国 01": 120}
	result, err := service.BestOfGroup(context.Background(), "节点选择", DelayRequest{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.Now != "美国 01" || result.Delay != 120 || dataplane.selections["节点选择"] != "美国 01" {
		t.Fatalf("best = %+v selections=%v", result, dataplane.selections)
	}
	if _, err := service.BestOfGroup(context.Background(), "自动", DelayRequest{}, nil); !errors.Is(err, ErrInvalid) {
		t.Fatalf("url-test group: %v", err)
	}
	dataplane.delays = map[string]int{}
	none, err := service.BestOfGroup(context.Background(), "节点选择", DelayRequest{}, nil)
	if err != nil || none.Now != "" {
		t.Fatalf("nothing alive = %+v, %v", none, err)
	}
}

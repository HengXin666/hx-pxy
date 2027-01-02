package clientprofile

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
)

// fakeSpeedProxy answers as the whole internet: fast.test plays fast.com,
// blob.test serves `size` bytes (honouring nothing, so the byte cap is
// the client's), broken.test answers 503. served counts body bytes sent.
func fakeSpeedProxy(t *testing.T, size int, served *atomic.Int64) int {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch {
		case request.Host == "fast.test" && request.URL.Path == "/":
			_, _ = writer.Write([]byte(`<html><script src="/app-abc123.js"></script></html>`))
		case request.Host == "fast.test" && request.URL.Path == "/app-abc123.js":
			_, _ = writer.Write([]byte(`var x={token:"PUBLICTOKEN",urlCount:5};`))
		case request.Host == "api.fast.test":
			if request.URL.Query().Get("token") != "PUBLICTOKEN" {
				writer.WriteHeader(http.StatusForbidden)
				return
			}
			_, _ = writer.Write([]byte(`{"targets":[{"url":"http://oca.test/speedtest?t=signed-ticket"}]}`))
		case request.Host == "broken.test":
			writer.WriteHeader(http.StatusServiceUnavailable)
		default:
			if request.Header.Get("Range") == "" {
				writer.WriteHeader(http.StatusBadRequest)
				return
			}
			writer.Header().Set("Content-Length", strconv.Itoa(size))
			chunk := make([]byte, 32<<10)
			for written := 0; written < size; written += len(chunk) {
				if size-written < len(chunk) {
					chunk = chunk[:size-written]
				}
				count, err := writer.Write(chunk)
				served.Add(int64(count))
				if err != nil {
					return
				}
			}
		}
	}))
	t.Cleanup(server.Close)
	_, port, _ := net.SplitHostPort(server.Listener.Addr().String())
	value, _ := strconv.Atoi(port)
	return value
}

func testSpeedEndpoints() *speedEndpoints {
	return &speedEndpoints{Cloudflare: "http://blob.test/__down", Google: "http://blob.test/chrome.deb",
		Apple: "http://broken.test/large", FastPage: "http://fast.test/", FastAPI: "http://api.fast.test/netflix/speedtest/v2"}
}

func TestMultiSpeedTestCapsEachDestinationAndSummarises(t *testing.T) {
	service, dataplane, _ := newTestService(t)
	dataplane.groups = probeGroups()
	service.speedEndpoints = testSpeedEndpoints()
	var served atomic.Int64
	setProbePort(t, service, fakeSpeedProxy(t, 3_000_000, &served))
	var start MultiSpeedStart
	var events []DestinationSpeed
	result, err := service.MultiSpeedTest(context.Background(),
		MultiSpeedRequest{Proxy: "节点选择", Mode: SpeedModeFull, MaxBytesPerDest: 1_000_000, MaxTotalBytes: 2_500_000},
		func(s MultiSpeedStart) { start = s }, func(entry DestinationSpeed) { events = append(events, entry) })
	if err != nil {
		t.Fatal(err)
	}
	if start.Node != "香港 01" || strings.Join(start.Destinations, ",") != "cloudflare,google,netflix,apple" {
		t.Fatalf("start = %+v", start)
	}
	if len(events) != 4 || len(result.Destinations) != 4 {
		t.Fatalf("events=%d destinations=%d", len(events), len(result.Destinations))
	}
	byID := map[string]DestinationSpeed{}
	for _, entry := range result.Destinations {
		byID[entry.ID] = entry
	}
	for _, id := range []string{"cloudflare", "google"} {
		if entry := byID[id]; entry.Error != "" || entry.Reason != "size_cap" || entry.Bytes < 1_000_000 || entry.Bytes > 1_000_000+64<<10 {
			t.Fatalf("%s = %+v", id, entry)
		}
	}
	netflix := byID["netflix"]
	if netflix.Error != "" || netflix.Kind != SpeedKindVideo || netflix.URL != "http://oca.test/speedtest" || netflix.Bytes == 0 {
		t.Fatalf("netflix = %+v", netflix)
	}
	if netflix.Bytes > 500_000+64<<10 {
		t.Fatalf("netflix should get only what the total budget left: %+v", netflix)
	}
	if apple := byID["apple"]; apple.Reason != "budget" && apple.Error == "" {
		t.Fatalf("apple = %+v", apple)
	}
	summary := result.Summary
	if summary.Tested != 3 || summary.TotalBytes > 2_500_000+3*(64<<10) || summary.MedianBytesPerSec <= 0 ||
		summary.MinBytesPerSec > summary.MedianBytesPerSec || summary.VideoMinBytesPerSec <= 0 || summary.VideoBand == "unknown" {
		t.Fatalf("summary = %+v", summary)
	}
}

func TestMultiSpeedTestFailingDestinationDoesNotStopOthers(t *testing.T) {
	service, dataplane, _ := newTestService(t)
	dataplane.groups = probeGroups()
	endpoints := testSpeedEndpoints()
	endpoints.FastPage = "http://broken.test/"
	service.speedEndpoints = endpoints
	var served atomic.Int64
	setProbePort(t, service, fakeSpeedProxy(t, 200_000, &served))
	result, err := service.MultiSpeedTest(context.Background(),
		MultiSpeedRequest{Proxy: "日本 01", Mode: SpeedModeFull, Destinations: []string{"netflix", "apple", "cloudflare"}}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]DestinationSpeed{}
	for _, entry := range result.Destinations {
		got[entry.ID] = entry
	}
	if !strings.Contains(got["netflix"].Error, "503") || got["apple"].Error != "HTTP 503" {
		t.Fatalf("failures = %+v / %+v", got["netflix"], got["apple"])
	}
	if cf := got["cloudflare"]; cf.Error != "" || cf.Reason != "complete" || cf.Bytes != 200_000 {
		t.Fatalf("cloudflare = %+v", cf)
	}
	if result.Summary.Tested != 1 || result.Summary.Failed != 2 || result.Summary.VideoBand != "unknown" {
		t.Fatalf("summary = %+v", result.Summary)
	}
}

func TestMultiSpeedRequestValidation(t *testing.T) {
	cases := []struct {
		name    string
		request MultiSpeedRequest
	}{
		{"no proxy", MultiSpeedRequest{}},
		{"unknown destination", MultiSpeedRequest{Proxy: "x", Destinations: []string{"youtube-real"}}},
		{"bad url", MultiSpeedRequest{Proxy: "x", URLs: []string{"ftp://x/file"}}},
		{"too many", MultiSpeedRequest{Proxy: "x", URLs: strings.Split(strings.Repeat("http://a.test/f,", 9)[:9*16-1], ",")}},
		{"bad mode", MultiSpeedRequest{Proxy: "x", Mode: "huge"}},
	}
	for _, test := range cases {
		if _, _, err := test.request.normalize(defaultSpeedEndpoints); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%s: %v", test.name, err)
		}
	}
	request, targets, err := MultiSpeedRequest{Proxy: "x", Mode: "full", Destinations: []string{"Google", "google"}, URLs: []string{"https://a.test/f?k=v"},
		MaxBytesPerDest: 1 << 40, MaxSecondsPerDest: 999, MaxTotalBytes: -1}.normalize(defaultSpeedEndpoints)
	if err != nil || len(targets) != 2 || targets[1].Label != "https://a.test/f" {
		t.Fatalf("targets = %+v, %v", targets, err)
	}
	if request.MaxBytesPerDest != MaxMultiBytesPerDest || request.MaxSecondsPerDest != MaxMultiSecondsPerDest || request.MaxTotalBytes != DefaultMultiTotalBytes {
		t.Fatalf("caps = %+v", request)
	}
}

func TestVideoBandAndSummary(t *testing.T) {
	for _, test := range []struct {
		mbps float64
		want string
	}{{30, "4k"}, {25, "4k"}, {10, "1080p"}, {4, "720p"}, {1, "low"}} {
		if got := videoBand(test.mbps * 1e6 / 8); got != test.want {
			t.Fatalf("%v Mbps = %s, want %s", test.mbps, got, test.want)
		}
	}
	summary := summarizeSpeeds([]DestinationSpeed{
		{Kind: SpeedKindCDN, Bytes: 10, AvgBytesPerSec: 4e6},
		{Kind: SpeedKindVideo, Bytes: 10, AvgBytesPerSec: 2e6},
		{Kind: SpeedKindVideo, Bytes: 10, AvgBytesPerSec: 1e6},
		{Kind: SpeedKindCDN, Error: "timeout"},
		{Kind: SpeedKindCDN, Reason: "budget"},
	})
	if summary.Tested != 3 || summary.Failed != 1 || summary.MedianBytesPerSec != 2e6 || summary.MinBytesPerSec != 1e6 ||
		summary.VideoMinBytesPerSec != 1e6 || summary.VideoBand != "1080p" || summary.TotalBytes != 30 {
		t.Fatalf("summary = %+v", summary)
	}
}

// TestMultiSpeedLightByDefault: a request that names no mode is light: two CDNs, 1 MB each, 2 MB in all, no video,
// whatever larger limits it asks for; full has to be asked for
func TestMultiSpeedLightByDefault(t *testing.T) {
	request, targets, err := MultiSpeedRequest{Proxy: "x", MaxBytesPerDest: 1 << 30, MaxSecondsPerDest: 60,
		MaxTotalBytes: 1 << 30}.normalize(defaultSpeedEndpoints)
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{}
	for _, target := range targets {
		ids = append(ids, target.ID)
		if target.Kind == SpeedKindVideo {
			t.Fatalf("light test has a video destination: %+v", targets)
		}
	}
	if request.Mode != SpeedModeLight || strings.Join(ids, ",") != "cloudflare,apple" ||
		request.MaxBytesPerDest != LightMultiBytesPerDest || request.MaxTotalBytes != LightMultiTotalBytes ||
		request.MaxSecondsPerDest != LightMultiSecondsPerDest || LightMultiTotalBytes > 2_000_000 {
		t.Fatalf("light = %+v %v", request, ids)
	}
	full, targets, err := MultiSpeedRequest{Proxy: "x", Mode: SpeedModeFull}.normalize(defaultSpeedEndpoints)
	if err != nil || full.MaxBytesPerDest != DefaultMultiBytesPerDest || len(targets) != len(DefaultSpeedDestinations) {
		t.Fatalf("full = %+v %d %v", full, len(targets), err)
	}
}

// TestMultiSpeedLightReadsAtMostTwoMB: a light test through a node that would serve 5 MB per destination reads
// at most 2 MB and reports it as bytesUsed; the full one reads more and says so too
func TestMultiSpeedLightReadsAtMostTwoMB(t *testing.T) {
	service, dataplane, _ := newTestService(t)
	dataplane.groups = probeGroups()
	endpoints := testSpeedEndpoints()
	endpoints.Apple = "http://blob.test/large"
	service.speedEndpoints = endpoints
	var served atomic.Int64
	setProbePort(t, service, fakeSpeedProxy(t, 5_000_000, &served))
	light, err := service.MultiSpeedTest(context.Background(), MultiSpeedRequest{Proxy: "日本 01"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if light.Mode != SpeedModeLight || len(light.Destinations) != 2 || light.BytesUsed <= 0 ||
		light.BytesUsed > LightMultiTotalBytes+2*(64<<10) || light.BytesUsed != light.Summary.TotalBytes {
		t.Fatalf("light = %+v", light)
	}
	full, err := service.MultiSpeedTest(context.Background(), MultiSpeedRequest{Proxy: "日本 01", Mode: SpeedModeFull,
		Destinations: []string{"cloudflare"}}, nil, nil)
	if err != nil || full.Mode != SpeedModeFull || full.BytesUsed < 4_000_000 {
		t.Fatalf("full = %+v, %v", full, err)
	}
}

func TestSteadyNeedsFourCloseRates(t *testing.T) {
	if steady([]float64{10, 10, 10}) || !steady([]float64{1, 10, 10.5, 11, 10}) || steady([]float64{10, 10, 20, 10}) ||
		steady([]float64{0, 0, 0, 0}) {
		t.Fatal("steady misjudged")
	}
}

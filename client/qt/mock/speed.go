package main

import (
	"hash/fnv"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/HengXin666/hx-pxy/internal/clientprofile/board"
)

// Stored speed results, the board's 测一下 and the automatic sampler (CLIENT_API §3.14), faked: the same shapes,
// one test at a time through the probe lock, a few dozen nodes seeded with results so 网速 sorting has something
// to sort. A test takes a few seconds so the row's spinner shows.

type speedResult struct {
	Node                string    `json:"node"`
	Source              string    `json:"source"`
	TestedAt            time.Time `json:"testedAt"`
	TotalBytes          int64     `json:"totalBytes"`
	MedianBytesPerSec   float64   `json:"medianBytesPerSec"`
	MinBytesPerSec      float64   `json:"minBytesPerSec"`
	VideoMinBytesPerSec float64   `json:"videoMinBytesPerSec"`
	VideoBand           string    `json:"videoBand"`
	Tested              int       `json:"tested"`
	Failed              int       `json:"failed"`
	Destinations        []obj     `json:"destinations"`
}

type speedState struct {
	mu      sync.Mutex
	history map[string][]speedResult // newest first, at most 10
	auto    bool
	metered bool
	budget  int   // monthlyMB; 0 = 1% of the subscription's quota
	used    int64 // bytes the sampler spent this month
	manual  int64 // bytes the user's tests spent this month
	last    obj
}

var mockSpeed = &speedState{}

const mockTestDelay = 3 * time.Second

func nameHash(name string) uint32 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(name))
	return h.Sum32()
}

func videoBandOf(bytesPerSec float64) string {
	mbps := bytesPerSec * 8 / 1e6
	switch {
	case mbps >= 25:
		return "4k"
	case mbps >= 8:
		return "1080p"
	case mbps >= 4:
		return "720p"
	}
	return "low"
}

// fakeSpeed is a believable result for a node, stable per node with a little wobble per run
func fakeSpeed(name, source string, at time.Time, run uint32, light bool) speedResult {
	h := nameHash(name)
	base := 0.4e6 + float64(h%40)*0.45e6 // 0.4 .. 18 MB/s
	wobble := 0.85 + float64((h>>8+run*37)%30)/100
	per := int64(8e6)
	if light {
		per = 1e6
	}
	dests := []obj{}
	speeds := []float64{}
	video := 0.0
	failed := 0
	for i, d := range []struct{ id, label, kind string }{
		{"cloudflare", "Cloudflare", "cdn"}, {"google", "Google 边缘", "video"},
		{"netflix", "Netflix Open Connect", "video"}, {"apple", "Apple CDN", "cdn"}} {
		if light && d.kind == "video" {
			continue // light: cloudflare and apple only
		}
		rate := base * wobble * (0.7 + float64((h>>uint(4*i))%7)/10)
		if (h>>uint(3*i))%11 == 0 && i > 0 {
			failed++
			dests = append(dests, obj{"id": d.id, "label": d.label, "kind": d.kind, "bytes": 0, "error": "HTTP 403"})
			continue
		}
		speeds = append(speeds, rate)
		if d.kind == "video" && (video == 0 || rate < video) {
			video = rate
		}
		dests = append(dests, obj{"id": d.id, "label": d.label, "kind": d.kind, "bytes": per, "ttfbMs": 120 + h%200,
			"elapsedMs": int64(float64(per) / rate * 1000), "avgBytesPerSec": rate, "peakBytesPerSec": rate * 1.3, "reason": "size_cap", "error": ""})
	}
	sort.Float64s(speeds)
	r := speedResult{Node: name, Source: source, TestedAt: at.UTC(), Tested: len(speeds), Failed: failed, Destinations: dests,
		TotalBytes: per * int64(len(speeds)), VideoBand: "unknown"}
	if len(speeds) > 0 {
		r.MedianBytesPerSec, r.MinBytesPerSec = speeds[len(speeds)/2], speeds[0]
	}
	if video > 0 {
		r.VideoMinBytesPerSec, r.VideoBand = video, videoBandOf(video)
	}
	return r
}

// speedSeed gives every fourth alive node a few past results (manual and automatic), once
func (s *server) speedSeed() {
	mockSpeed.mu.Lock()
	defer mockSpeed.mu.Unlock()
	if mockSpeed.history != nil {
		return
	}
	mockSpeed.history = map[string][]speedResult{}
	names := make([]string, 0, len(s.nodes))
	for name, n := range s.nodes {
		if n.Alive {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	now := time.Now()
	for i, name := range names {
		if i%4 != 0 || len(mockSpeed.history) >= 80 {
			continue
		}
		list := []speedResult{}
		for run := 0; run < 1+int(nameHash(name)%6); run++ {
			source := "auto"
			if run%3 == 0 {
				source = "manual"
			}
			list = append(list, fakeSpeed(name, source, now.Add(-time.Duration(run*7+1+i%5)*time.Hour), uint32(run), source == "auto"))
		}
		mockSpeed.history[name] = list
	}
	mockSpeed.used, mockSpeed.manual = 6*1000*1000, 31*1000*1000
	mockSpeed.last = obj{"node": names[0], "at": now.Add(-14 * time.Minute).UTC(), "medianBytesPerSec": 6.2e6, "videoBand": "1080p", "totalBytes": 12000000}
}

// speedJoin is each node's newest result for the board (board.Joins.Speed)
func (s *server) speedJoin() map[string]board.Speed {
	s.speedSeed()
	mockSpeed.mu.Lock()
	defer mockSpeed.mu.Unlock()
	out := map[string]board.Speed{}
	for name, list := range mockSpeed.history {
		if len(list) == 0 {
			continue
		}
		r := list[0]
		out[name] = board.Speed{MedianBytesPerSec: r.MedianBytesPerSec, MinBytesPerSec: r.MinBytesPerSec,
			VideoMinBytesPerSec: r.VideoMinBytesPerSec, VideoBand: r.VideoBand, Source: r.Source, TestedAt: r.TestedAt}
	}
	return out
}

// samplerView is GET /speed/sampler: the monthly budget (the user's monthlyMB, else 1% of a 100 GB subscription) and the test
// traffic ledger
func samplerView() obj {
	const quota = int64(100) * 1000 * 1000 * 1000
	budget := obj{"bytes": quota / 100, "source": "subscription", "subscription": "p_mock", "quotaBytes": quota}
	if mockSpeed.budget > 0 {
		budget = obj{"bytes": int64(mockSpeed.budget) * 1000 * 1000, "source": "setting"}
	}
	total := mockSpeed.used + mockSpeed.manual
	v := obj{"auto": mockSpeed.auto, "metered": mockSpeed.metered, "monthlyMB": mockSpeed.budget, "chosen": mockSpeed.auto,
		"budget": budget, "usedMonthBytes": mockSpeed.used, "usedTodayBytes": int64(2000000),
		"traffic": obj{"todayBytes": int64(3900000), "monthBytes": total, "autoTodayBytes": int64(2000000), "autoMonthBytes": mockSpeed.used,
			"manualTodayBytes": int64(1900000), "manualMonthBytes": mockSpeed.manual,
			"bySubscription": []obj{{"id": "p_mock", "name": "mock 订阅", "monthBytes": total, "quotaBytes": quota}}},
		"state": "off", "reason": "", "current": "", "error": "", "last": mockSpeed.last}
	switch {
	case !mockSpeed.auto:
	case mockSpeed.metered:
		v["state"], v["reason"] = "waiting", "metered"
	case mockSpeed.used >= budget["bytes"].(int64):
		v["state"], v["reason"] = "waiting", "budget"
	default:
		v["state"], v["nextAt"] = "idle", time.Now().Add(17*time.Minute).UTC()
	}
	return v
}

func (s *server) speedRoutes(m *http.ServeMux) {
	m.HandleFunc("GET "+prefix+"/speed/history", func(w http.ResponseWriter, r *http.Request) {
		node := strings.TrimSpace(r.URL.Query().Get("node"))
		if node == "" {
			writeErr(w, 400, "invalid_request", "node is required")
			return
		}
		s.mu.Lock()
		s.speedSeed()
		s.mu.Unlock()
		mockSpeed.mu.Lock()
		list := append([]speedResult{}, mockSpeed.history[node]...)
		mockSpeed.mu.Unlock()
		writeJSON(w, obj{"node": node, "results": list})
	})
	m.HandleFunc("POST "+prefix+"/speed/test", func(w http.ResponseWriter, r *http.Request) {
		node := strings.TrimSpace(r.URL.Query().Get("node"))
		s.mu.Lock()
		n := s.nodes[node]
		s.speedSeed()
		s.mu.Unlock()
		if n == nil {
			writeErr(w, 404, "not_found", "没有这个节点")
			return
		}
		if !s.probe.TryLock() {
			writeErr(w, 409, "probe_busy", "another latency or speed test is running")
			return
		}
		defer s.probe.Unlock()
		select {
		case <-r.Context().Done():
			return
		case <-time.After(mockTestDelay):
		}
		mockSpeed.mu.Lock()
		list := mockSpeed.history[node]
		res := fakeSpeed(node, "manual", time.Now(), uint32(len(list)+1), r.URL.Query().Get("mode") != "full")
		list = append([]speedResult{res}, list...)
		if len(list) > 10 {
			list = list[:10]
		}
		mockSpeed.history[node] = list
		mockSpeed.mu.Unlock()
		mockSpeed.mu.Lock()
		mockSpeed.manual += res.TotalBytes
		mockSpeed.mu.Unlock()
		summary := obj{"tested": res.Tested, "failed": res.Failed, "totalBytes": res.TotalBytes, "medianBytesPerSec": res.MedianBytesPerSec,
			"minBytesPerSec": res.MinBytesPerSec, "videoMinBytesPerSec": res.VideoMinBytesPerSec, "videoBand": res.VideoBand}
		mode := "light"
		if r.URL.Query().Get("mode") == "full" {
			mode = "full"
		}
		writeJSON(w, obj{"node": node, "mode": mode, "bytesUsed": res.TotalBytes, "destinations": res.Destinations, "summary": summary})
	})
	m.HandleFunc("GET "+prefix+"/speed/sampler", s.read(func(*http.Request) any {
		s.speedSeed()
		mockSpeed.mu.Lock()
		defer mockSpeed.mu.Unlock()
		return samplerView()
	}))
	m.HandleFunc("PUT "+prefix+"/speed/sampler", s.write(func(w http.ResponseWriter, _ *http.Request, b obj) (any, bool) {
		s.speedSeed()
		mockSpeed.mu.Lock()
		defer mockSpeed.mu.Unlock()
		if v, ok := b["auto"].(bool); ok {
			mockSpeed.auto = v
		}
		if v, ok := b["metered"].(bool); ok {
			mockSpeed.metered = v
		}
		if v, ok := b["monthlyMB"].(float64); ok {
			if v < 0 || v > 100000 {
				writeErr(w, 400, "invalid_request", "monthlyMB out of range")
				return nil, false
			}
			mockSpeed.budget = int(v)
		}
		return samplerView(), false
	}))
	m.HandleFunc("POST "+prefix+"/speed/sampler/run", s.write(func(http.ResponseWriter, *http.Request, obj) (any, bool) {
		mockSpeed.mu.Lock()
		defer mockSpeed.mu.Unlock()
		return samplerView(), false
	}))
}

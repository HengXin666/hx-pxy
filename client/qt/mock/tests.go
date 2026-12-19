package main

import (
	"encoding/json"
	"fmt"
	"math"
	mrand "math/rand"
	"net/http"
	"strconv"
	"time"
)

// Real latency, 优选 and the speed test (CLIENT_API §3.3, §3.5), faked: same shapes, same one-at-a-time rule.

func (s *server) testRoutes(m *http.ServeMux) {
	m.HandleFunc("POST "+prefix+"/proxies/{name}/real-delay", func(w http.ResponseWriter, r *http.Request) {
		if !s.probe.TryLock() {
			writeErr(w, 409, "probe_busy", "another latency or speed test is running")
			return
		}
		defer s.probe.Unlock()
		time.Sleep(time.Duration(150+mrand.Intn(300)) * time.Millisecond)
		s.mu.Lock()
		defer s.mu.Unlock()
		n := s.resolve(r.PathValue("name"))
		if n.Name == "" {
			writeErr(w, 404, "not_found", "没有这个节点")
			return
		}
		if !n.Alive || mrand.Intn(15) == 0 {
			writeJSON(w, obj{"node": n.Name, "delay": 0, "cold": 0, "error": "timeout"})
			return
		}
		warm := 20 + int(mrand.ExpFloat64()*90)
		writeJSON(w, obj{"node": n.Name, "delay": warm, "cold": warm*2 + 40 + mrand.Intn(80)})
	})
	m.HandleFunc("POST "+prefix+"/groups/{name}/best", func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(700 * time.Millisecond)
		s.write(func(w http.ResponseWriter, r *http.Request, _ obj) (any, bool) {
			g := s.find(r.PathValue("name"))
			if g == nil {
				writeErr(w, 404, "not_found", "没有这个代理组")
				return nil, false
			}
			if g.Type != "select" {
				writeErr(w, 400, "invalid_request", g.Type+" groups choose their member by themselves")
				return nil, false
			}
			delays, best, bestDelay := obj{}, "", 0
			for _, name := range g.All {
				n := s.resolve(name)
				if n.Type == "direct" || n.Type == "reject" || n.Name == "" {
					continue
				}
				if mrand.Intn(12) == 0 {
					n.Delay, n.Alive = 0, false
				} else {
					n.Delay, n.Alive = 40+int(mrand.ExpFloat64()*180), true
				}
				delays[name] = n.Delay
				if n.Delay > 0 && (bestDelay == 0 || n.Delay < bestDelay) {
					best, bestDelay = name, n.Delay
				}
			}
			changed := best != "" && best != g.Now
			if changed {
				g.Now = best
			}
			s.publish("groups", s.groupsView())
			return obj{"group": g.Name, "now": best, "delay": bestDelay, "delays": delays}, changed
		})(w, r)
	})
	m.HandleFunc("GET "+prefix+"/speedtest", s.speedTest)
}

// speedTest streams a believable download: ramp up, wobble around a per-node speed, stop at the byte or time cap.
func (s *server) speedTest(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	s.mu.Lock()
	n := s.resolve(q.Get("proxy"))
	s.mu.Unlock()
	if q.Get("proxy") == "" || n.Name == "" {
		writeErr(w, 400, "invalid_request", "proxy is required")
		return
	}
	if !s.probe.TryLock() {
		writeErr(w, 409, "probe_busy", "another latency or speed test is running")
		return
	}
	defer s.probe.Unlock()
	maxBytes, _ := strconv.ParseInt(q.Get("maxBytes"), 10, 64)
	if maxBytes <= 0 {
		maxBytes = 25_000_000
	}
	maxSeconds, _ := strconv.Atoi(q.Get("maxSeconds"))
	if maxSeconds <= 0 {
		maxSeconds = 15
	}
	url := q.Get("url")
	if url == "" {
		url = "https://speed.cloudflare.com/__down?bytes=25000000"
	}
	fl := w.(http.Flusher)
	w.Header().Set("Content-Type", "text/event-stream")
	emit := func(ev string, v any) {
		b, _ := json.Marshal(v)
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev, b)
		fl.Flush()
	}
	emit("start", obj{"node": n.Name, "url": url, "maxBytes": maxBytes, "maxSeconds": maxSeconds})
	target := 3e6 + float64(len(n.Name)%7)*2.2e6 // bytes/s, stable per node
	var bytes int64
	peak, start := 0.0, time.Now()
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for i := 1; ; i++ {
		select {
		case <-r.Context().Done():
			return
		case <-tick.C:
		}
		ramp := math.Min(1, float64(i)/6)
		rate := target * ramp * (0.8 + 0.4*mrand.Float64())
		bytes += int64(rate / 4)
		peak = math.Max(peak, rate)
		el := time.Since(start)
		emit("progress", obj{"bytes": bytes, "elapsedMs": el.Milliseconds(), "bytesPerSec": rate, "avgBytesPerSec": float64(bytes) / el.Seconds()})
		reason := ""
		if bytes >= maxBytes {
			reason = "size_cap"
		} else if el >= time.Duration(maxSeconds)*time.Second {
			reason = "time_cap"
		}
		if reason != "" {
			emit("done", obj{"node": n.Name, "url": url, "bytes": bytes, "elapsedMs": el.Milliseconds(), "ttfbMs": 180,
				"avgBytesPerSec": float64(bytes) / el.Seconds(), "peakBytesPerSec": peak, "reason": reason})
			return
		}
	}
}

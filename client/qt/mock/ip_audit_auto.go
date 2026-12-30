package main

import (
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/HengXin666/hx-pxy/internal/ipaudit"
)

// 自动 IP 验货 (CLIENT_API §3.12), faked: on, every 24 h, the last pass done an hour ago, the five class groups
// with canned counts; 立即验一遍 shows a pass halfway

// kept here rather than on server, so this fake stays one file
var ipAuto = struct {
	sync.Mutex
	on    bool
	hours int
}{on: true, hours: 24}

func (s *server) ipAutoRoutes(m *http.ServeMux) {
	status := func(running bool) obj {
		now := time.Now()
		last := obj{"startedAt": now.Add(-70 * time.Minute), "finishedAt": now.Add(-62 * time.Minute), "nodes": 7000,
			"traced": 6981, "traceFailed": 19, "uniqueExits": 214, "audited": 37, "cacheHits": 177, "shared": 6767}
		st := obj{"auto": ipAuto.on, "everyHours": ipAuto.hours, "slots": 4, "state": "idle", "last": last,
			"nextAt": now.Add(time.Duration(ipAuto.hours)*time.Hour - 62*time.Minute)}
		if !ipAuto.on {
			st["state"] = "off"
		} else if running {
			st["state"] = "running"
			st["current"] = obj{"startedAt": now, "nodes": 7000, "traced": 2400, "uniqueExits": 96, "audited": 12}
		}
		return st
	}
	m.HandleFunc("GET "+prefix+"/ip-audit/auto", func(w http.ResponseWriter, _ *http.Request) {
		ipAuto.Lock()
		defer ipAuto.Unlock()
		writeJSON(w, status(false))
	})
	m.HandleFunc("PUT "+prefix+"/ip-audit/auto", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Auto       *bool `json:"auto"`
			EveryHours *int  `json:"everyHours"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		ipAuto.Lock()
		defer ipAuto.Unlock()
		if body.Auto != nil {
			ipAuto.on = *body.Auto
		}
		if body.EveryHours != nil {
			ipAuto.hours = *body.EveryHours
		}
		writeJSON(w, status(false))
	})
	m.HandleFunc("POST "+prefix+"/ip-audit/auto/run", func(w http.ResponseWriter, _ *http.Request) {
		ipAuto.Lock()
		defer ipAuto.Unlock()
		writeJSON(w, status(true))
	})
	m.HandleFunc("GET "+prefix+"/ip-audit/classes", func(w http.ResponseWriter, _ *http.Request) {
		counts := []int{412, 1830, 2210, 960, 147}
		out := make([]obj, 0, len(ipaudit.Classes))
		for i, c := range ipaudit.Classes {
			out = append(out, obj{"id": c.ID, "group": c.Group, "rule": c.Rule, "count": counts[i%len(counts)]})
		}
		writeJSON(w, out)
	})
}

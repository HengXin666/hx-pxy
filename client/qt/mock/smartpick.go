package main

import (
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
)

// 智能选配 (CLIENT_API §3.15): seeded purpose × region slots with scores, a pending challenger, a last switch and a
// pinned group, so the 智能选配 page shows every state; PUT turns a slot on (and the purpose's other regions off),
// unpin clears the pin. Nothing is scored for real: a slot turned on reads `waiting` until the next GET.

type smartSlot struct {
	purpose, purposeLabel, region, regionLabel, group string
	enabled, pinned                                   bool
	current, reason                                   string
	candidates                                        int
	score, best                                       obj
	pending, lastSwitch                               obj
	roundAgo                                          time.Duration
}

type smartState struct {
	mu    sync.Mutex
	slots []*smartSlot
}

func bd(node string, delay int, bps float64, known bool, band string, lat, speed, purity float64) obj {
	return obj{"node": node, "delayMs": delay, "medianBytesPerSec": bps, "speedKnown": known, "band": band,
		"latency": lat, "speed": speed, "purity": purity, "total": 100 * (0.35*lat + 0.40*speed + 0.25*purity)}
}

func newSmartState() *smartState {
	regions := [][2]string{{"any", "任意地区"}, {"HK", "香港"}, {"JP", "日本"}, {"SG", "新加坡"}, {"US", "美国"}, {"TW", "台湾"}}
	purposes := [][3]string{
		{"default", "默认出口", "漏网之鱼"},
		{"ai", "AI", "CLAUDE"},
		{"streaming", "流媒体", "🎥 Netflix"},
		{"residential-clean", "干净住宅", "住宅-干净"},
		{"datacenter-clean", "干净机房", "机房-干净"},
		{"gemini", "Gemini", ""},
	}
	st := &smartState{}
	for _, p := range purposes {
		for _, r := range regions {
			if p[0] == "gemini" && r[0] != "any" {
				continue // its group is gone; only the slot that was on is listed
			}
			reason := "disabled"
			if p[2] == "" {
				reason = "no_group"
			}
			st.slots = append(st.slots, &smartSlot{purpose: p[0], purposeLabel: p[1], region: r[0], regionLabel: r[1],
				group: p[2], reason: reason, candidates: 3 + len(r[1])%4})
		}
	}
	set := func(id string, fn func(s *smartSlot)) {
		for _, s := range st.slots {
			if s.purpose+":"+s.region == id {
				fn(s)
			}
		}
	}
	set("default:any", func(s *smartSlot) {
		s.enabled, s.reason, s.candidates, s.roundAgo = true, "keep_best", 18, 7*time.Minute
		s.current = "🇭🇰香港02"
		s.score = bd("🇭🇰香港02", 46, 9.6e6, true, "clean", 1, 0.95, 0.8)
		s.best = s.score
		s.lastSwitch = obj{"from": "🇺🇸美国洛杉矶01", "to": "🇭🇰香港02", "reason": "switched_better", "at": time.Now().Add(-3 * time.Hour).UTC().Format(time.RFC3339)}
	})
	set("ai:US", func(s *smartSlot) {
		s.enabled, s.reason, s.candidates, s.roundAgo = true, "confirming", 6, 4*time.Minute
		s.current = "🇺🇸美国洛杉矶03"
		s.score = bd("🇺🇸美国洛杉矶03", 182, 2.1e6, true, "fair", 0.86, 0.61, 0.5)
		s.best = bd("🇺🇸美国洛杉矶05", 151, 7.8e6, true, "native-residential", 0.89, 0.89, 1)
		s.pending = obj{"node": "🇺🇸美国洛杉矶05", "rounds": 1}
	})
	set("streaming:JP", func(s *smartSlot) {
		s.enabled, s.reason, s.candidates, s.roundAgo = true, "switched_better", 4, 12*time.Minute
		s.current = "🇯🇵日本东京02"
		s.score = bd("🇯🇵日本东京02", 88, 11.2e6, true, "clean", 0.96, 0.98, 0.8)
		s.best = s.score
		s.lastSwitch = obj{"from": "🇯🇵日本东京01", "to": "🇯🇵日本东京02", "reason": "autopick", "at": time.Now().Add(-12 * time.Minute).UTC().Format(time.RFC3339)}
	})
	set("residential-clean:US", func(s *smartSlot) {
		s.enabled, s.pinned, s.reason, s.candidates, s.roundAgo = true, true, "pinned", 3, 9*time.Minute
		s.current = "🇺🇸美国洛杉矶02"
		s.score = bd("🇺🇸美国洛杉矶02", 240, 0, false, "clean", 0.8, 0.5, 0.8)
		s.best = bd("🇺🇸美国洛杉矶06", 196, 5.1e6, true, "native-residential", 0.85, 0.82, 1)
	})
	set("gemini:any", func(s *smartSlot) { s.enabled, s.reason, s.candidates = true, "no_group", 0 })
	return st
}

func (s *smartSlot) view(now time.Time) obj {
	o := obj{"id": s.purpose + ":" + s.region, "purpose": s.purpose, "purposeLabel": s.purposeLabel, "region": s.region,
		"regionLabel": s.regionLabel, "group": s.group, "enabled": s.enabled, "pinned": s.pinned, "current": s.current,
		"candidates": s.candidates, "reason": s.reason}
	if !s.enabled && s.reason != "no_group" {
		o["reason"] = "disabled"
	}
	for k, v := range map[string]obj{"score": s.score, "best": s.best, "pending": s.pending, "lastSwitch": s.lastSwitch} {
		if v != nil && s.enabled {
			o[k] = v
		}
	}
	if s.enabled && s.roundAgo > 0 {
		o["roundAt"] = now.Add(-s.roundAgo).UTC().Format(time.RFC3339)
	}
	return o
}

var smartRegionRe = regexp.MustCompile(`^(any|[A-Z]{2})$`)

func (s *server) smartPickRoutes(m *http.ServeMux) {
	st := s.smart
	find := func(id string) *smartSlot {
		for _, sl := range st.slots {
			if sl.purpose+":"+sl.region == id {
				return sl
			}
		}
		return nil
	}
	m.HandleFunc("GET "+prefix+"/smart-pick", func(w http.ResponseWriter, _ *http.Request) {
		st.mu.Lock()
		defer st.mu.Unlock()
		now := time.Now()
		slots := []obj{}
		for _, sl := range st.slots {
			if sl.enabled && sl.reason == "waiting" { // the "round" ran
				sl.reason, sl.roundAgo = "keep_best", time.Second
			}
			slots = append(slots, sl.view(now))
		}
		writeJSON(w, obj{"weights": obj{"latency": 0.35, "speed": 0.40, "purity": 0.25}, "switchMargin": 1.2,
			"confirmRounds": 2, "slotsPerRound": 4, "nextAt": now.Add(13 * time.Minute).UTC().Format(time.RFC3339), "slots": slots})
	})
	m.HandleFunc("PUT "+prefix+"/smart-pick/slots/{id}", s.write(func(w http.ResponseWriter, r *http.Request, b obj) (any, bool) {
		st.mu.Lock()
		defer st.mu.Unlock()
		id := r.PathValue("id")
		on, ok := b["enabled"].(bool)
		if !ok {
			writeErr(w, 400, "invalid_request", "enabled is required")
			return nil, false
		}
		purpose, region, _ := strings.Cut(id, ":")
		if !smartRegionRe.MatchString(region) {
			writeErr(w, 400, "invalid_request", "地区要是 any 或两个字母")
			return nil, false
		}
		sl := find(id)
		if sl == nil {
			writeErr(w, 400, "invalid_request", "未知用途: "+purpose)
			return nil, false
		}
		if on {
			for _, o := range st.slots {
				if o.purpose == purpose && o != sl {
					o.enabled = false
				}
			}
		}
		sl.enabled = on
		if on && sl.group != "" && sl.reason == "disabled" {
			sl.reason = "waiting"
		}
		if !on && sl.group != "" {
			sl.reason = "disabled"
		}
		return sl.view(time.Now()), false
	}))
	m.HandleFunc("POST "+prefix+"/smart-pick/slots/{id}/unpin", s.write(func(w http.ResponseWriter, r *http.Request, _ obj) (any, bool) {
		st.mu.Lock()
		defer st.mu.Unlock()
		sl := find(r.PathValue("id"))
		if sl == nil || sl.group == "" {
			writeErr(w, 404, "not_found", "运行配置里没有这个用途的组")
			return nil, false
		}
		for _, o := range st.slots {
			if o.purpose == sl.purpose {
				o.pinned = false
				if o.reason == "pinned" {
					o.reason = "within_margin"
				}
			}
		}
		return sl.view(time.Now()), false
	}))
}

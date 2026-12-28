package main

import (
	"encoding/json"
	"fmt"
	mrand "math/rand"
	"net/http"
	"strings"
	"time"

	"github.com/HengXin666/hx-pxy/internal/clientprofile/groupsdelta"
)

func (s *server) groupRoutes(m *http.ServeMux) {
	m.HandleFunc("GET "+prefix+"/groups", s.read(func(*http.Request) any { return s.groupsView() }))
	m.HandleFunc("PUT "+prefix+"/groups/{name}", s.write(func(w http.ResponseWriter, r *http.Request, b obj) (any, bool) {
		g := s.find(r.PathValue("name"))
		now, _ := b["now"].(string)
		if g == nil || g.Type != "select" {
			writeErr(w, 404, "not_found", "没有这个可选择的代理组")
			return nil, false
		}
		for _, n := range g.All {
			if n == now {
				if now != g.Now && !s.keepOnSwitch {
					s.closeVia(g.Name)
				}
				g.Now = now
				s.publishGroups()
				return s.groupView(g), true
			}
		}
		writeErr(w, 400, "bad_node", "组里没有这个节点")
		return nil, false
	}))
	delay := func(n *node) {
		if mrand.Intn(12) == 0 {
			n.Delay, n.Alive = 0, false
		} else {
			n.Delay, n.Alive = 40+int(mrand.ExpFloat64()*180), true
		}
	}
	m.HandleFunc("POST "+prefix+"/groups/{name}/delay", func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(700 * time.Millisecond)
		s.write(func(w http.ResponseWriter, r *http.Request, _ obj) (any, bool) {
			g := s.find(r.PathValue("name"))
			if g == nil {
				writeErr(w, 404, "not_found", "没有这个代理组")
				return nil, false
			}
			out := obj{}
			for _, name := range g.All {
				if n, ok := s.nodes[name]; ok && n.Type != "direct" && n.Type != "reject" {
					delay(n)
					out[name] = n.Delay
				}
			}
			s.publishGroups()
			return out, false
		})(w, r)
	})
	// one node at a time, as the client's streaming group test calls it: answers arrive spread out like real tests
	m.HandleFunc("POST "+prefix+"/proxies/{name}/delay", func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(time.Duration(120+mrand.Intn(900)) * time.Millisecond)
		s.write(func(w http.ResponseWriter, r *http.Request, _ obj) (any, bool) {
			n, ok := s.nodes[r.PathValue("name")]
			if !ok {
				writeErr(w, 404, "not_found", "没有这个节点")
				return nil, false
			}
			delay(n)
			s.publishGroups()
			return obj{"delay": n.Delay}, false
		})(w, r)
	})
}

func (s *server) events(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, 500, "no_flush", "streaming unsupported")
		return
	}
	topics := map[string]bool{}
	q := r.URL.Query().Get("topics")
	if q == "" {
		q = "state,traffic"
	}
	for _, t := range strings.Split(q, ",") {
		topics[strings.TrimSpace(t)] = true
	}
	ch := make(chan [2]string, 64)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	s.mu.Lock()
	s.subs[ch] = topics
	first, _ := json.Marshal(s.status())
	fwd, _ := json.Marshal(s.forwards.list())
	var snapshot []byte
	if topics["groups.delta"] { // like hx-pxyd: the whole list once, then only changes
		stream := &deltaStream{version: 1, last: s.groupsView()}
		s.deltas[ch] = stream
		snapshot, _ = json.Marshal(groupsdelta.Snapshot{Version: stream.version, Groups: stream.last})
	}
	s.mu.Unlock()
	defer func() { s.mu.Lock(); delete(s.subs, ch); delete(s.deltas, ch); s.mu.Unlock() }()
	if topics["state"] {
		fmt.Fprintf(w, "event: state\ndata: %s\n\n", first)
	}
	if topics["forwards"] { // like hx-pxyd: the list once on connect, then on every change
		fmt.Fprintf(w, "event: forwards\ndata: %s\n\n", fwd)
	}
	if snapshot != nil {
		fmt.Fprintf(w, "event: groups.snapshot\ndata: %s\n\n", snapshot)
	}
	fl.Flush()
	hb := time.NewTicker(15 * time.Second)
	defer hb.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-hb.C:
			fmt.Fprint(w, ": ping\n\n")
		case ev := <-ch:
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev[0], ev[1])
		}
		fl.Flush()
	}
}

package main

import (
	"fmt"
	"net/http"
	"strings"
	"time"
)

// ---- /api/v1/client/forwards: the 端口映射 page (docs/CLIENT_API.md §3.8) ----
// No ssh runs: a forward that is switched on goes starting → running after mockStartDelay, except targets ending in
// ".internal", which fail with an ssh error line and a retry time. Two hand-written systemd units are offered for
// adoption (one adopts, pg-tunnel fails and is rolled back) and a third is unsupported (-D).

const mockStartDelay = 1200 * time.Millisecond

type forwards struct {
	items []obj
	units []obj // import-systemd candidates still offered
	seq   int
}

func newForwards() *forwards {
	now := time.Now().UTC()
	f := &forwards{}
	f.items = []obj{
		forwardItem("pf_dev", "开发机 Jupyter", "loli@192.0.2.10", 18888, "127.0.0.1", 8888, true, "", now.Add(-3*time.Hour)),
		forwardItem("pf_db", "测试库 PostgreSQL", "hx@db.internal", 15432, "127.0.0.1", 5432, true, "", now.Add(-26*time.Hour)),
		forwardItem("pf_grafana", "Grafana", "nas", 13000, "10.0.0.8", 3000, false, "", now.Add(-72*time.Hour)),
	}
	f.items[0]["status"] = obj{"state": "running", "healthy": true, "lastError": "", "since": now.Add(-3 * time.Hour).Format(time.RFC3339), "restarts": 1}
	f.items[1]["status"] = failedStatus(now, 6)
	f.units = []obj{
		unitCandidate("vm-fwd-18787.service", "loli@192.0.2.10", 18787, 8787, true, true, ""),
		unitCandidate("pg-tunnel.service", "hx@pg.example.com", 25432, 5432, false, true, ""),
		unitCandidate("socks-home.service", "home", 1080, 0, true, true, "ssh -D (dynamic forwarding) is not supported"),
	}
	return f
}

func forwardItem(id, name, target string, localPort int, remoteHost string, remotePort int, enabled bool, unit string, created time.Time) obj {
	state := "stopped"
	if enabled {
		state = "starting"
	}
	return obj{"id": id, "name": name, "target": target, "identity": "", "localHost": "127.0.0.1", "localPort": localPort,
		"remoteHost": remoteHost, "remotePort": remotePort, "enabled": enabled, "note": "", "adoptedUnit": unit,
		"createdAt": created.Format(time.RFC3339), "updatedAt": created.Format(time.RFC3339),
		"localAddress": fmt.Sprintf("127.0.0.1:%d", localPort),
		"status":       obj{"state": state, "healthy": false, "lastError": "", "since": time.Now().UTC().Format(time.RFC3339), "restarts": 0}}
}

func failedStatus(now time.Time, restarts int) obj {
	return obj{"state": "failed", "healthy": false, "since": now.Format(time.RFC3339), "restarts": restarts,
		"lastError":   "ssh: connect to host db.internal port 22: Connection refused",
		"nextRetryAt": now.Add(32 * time.Second).Format(time.RFC3339Nano)}
}

func unitCandidate(unit, target string, localPort, remotePort int, active, enabled bool, reason string) obj {
	return obj{"unit": unit, "path": "/home/hx/.config/systemd/user/" + unit, "name": strings.TrimSuffix(unit, ".service"),
		"target": target, "identity": "", "localHost": "127.0.0.1", "localPort": localPort, "remoteHost": "127.0.0.1",
		"remotePort": remotePort, "active": active, "unitEnabled": enabled, "supported": reason == "", "reason": reason}
}

func (f *forwards) find(id string) (int, obj) {
	for i, item := range f.items {
		if item["id"] == id {
			return i, item
		}
	}
	return -1, nil
}

func (f *forwards) list() obj {
	// copies of the items: GET encodes after the lock is released while a start timer may replace a status
	items := make([]obj, 0, len(f.items))
	for _, item := range f.items {
		c := obj{}
		for k, v := range item {
			c[k] = v
		}
		items = append(items, c)
	}
	return obj{"forwards": items}
}

// start marks a forward starting and, after mockStartDelay, running or failed. Caller holds s.mu.
func (s *server) startForward(item obj) {
	status := obj{"state": "starting", "healthy": false, "lastError": "", "since": time.Now().UTC().Format(time.RFC3339), "restarts": 0}
	if old, ok := item["status"].(obj); ok {
		status["restarts"] = old["restarts"]
	}
	item["status"] = status
	id := item["id"]
	time.AfterFunc(mockStartDelay, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		_, cur := s.forwards.find(id.(string))
		if cur == nil || cur["enabled"] != true {
			return
		}
		now := time.Now().UTC()
		if strings.HasSuffix(cur["target"].(string), ".internal") {
			restarts, _ := status["restarts"].(int)
			cur["status"] = failedStatus(now, restarts+1)
		} else {
			cur["status"] = obj{"state": "running", "healthy": true, "lastError": "", "since": now.Format(time.RFC3339), "restarts": status["restarts"]}
		}
		s.publish("forwards", s.forwards.list())
	})
}

// forwardInput validates a POST / PUT body like portforward.Input.normalize; ok false means an error was written.
func (s *server) forwardInput(w http.ResponseWriter, b obj, skip string) (obj, bool) {
	str := func(k string) string { v, _ := b[k].(string); return strings.TrimSpace(v) }
	num := func(k string) int { v, _ := b[k].(float64); return int(v) }
	in := obj{"name": str("name"), "target": str("target"), "identity": str("identity"), "localHost": str("localHost"),
		"localPort": num("localPort"), "remoteHost": str("remoteHost"), "remotePort": num("remotePort"), "note": str("note")}
	if in["localHost"] == "" {
		in["localHost"] = "127.0.0.1"
	}
	if in["remoteHost"] == "" {
		in["remoteHost"] = "127.0.0.1"
	}
	switch {
	case in["target"] == "" || strings.HasPrefix(in["target"].(string), "-"):
		writeErr(w, 400, "invalid_request", "invalid port forward: target is required")
		return nil, false
	case in["localHost"] != "127.0.0.1" && in["localHost"] != "::1" && in["localHost"] != "localhost":
		writeErr(w, 400, "invalid_request", "invalid port forward: localHost must be a loopback address")
		return nil, false
	case in["localPort"].(int) < 1 || in["localPort"].(int) > 65535 || in["remotePort"].(int) < 1 || in["remotePort"].(int) > 65535:
		writeErr(w, 400, "invalid_request", "invalid port forward: ports must be 1-65535")
		return nil, false
	}
	if in["name"] == "" {
		in["name"] = fmt.Sprintf("%s:%d", in["target"], in["remotePort"])
	}
	for _, item := range s.forwards.items {
		if item["id"] != skip && item["localHost"] == in["localHost"] && item["localPort"] == in["localPort"] {
			writeErr(w, 409, "forward_port_taken", "local address already forwarded")
			return nil, false
		}
	}
	return in, true
}

func (s *server) forwardRoutes(m *http.ServeMux) {
	p := prefix + "/forwards"
	m.HandleFunc("GET "+p, s.read(func(*http.Request) any { return s.forwards.list() }))
	m.HandleFunc("POST "+p, s.write(func(w http.ResponseWriter, _ *http.Request, b obj) (any, bool) {
		in, ok := s.forwardInput(w, b, "")
		if !ok {
			return nil, false
		}
		if len(s.forwards.items) >= 64 {
			writeErr(w, 409, "too_many_forwards", "too many port forwards")
			return nil, false
		}
		s.forwards.seq++
		enabled := b["enabled"] != false
		item := forwardItem(fmt.Sprintf("pf_new%d", s.forwards.seq), in["name"].(string), in["target"].(string), in["localPort"].(int),
			in["remoteHost"].(string), in["remotePort"].(int), enabled, "", time.Now().UTC())
		item["identity"], item["note"] = in["identity"], in["note"]
		s.forwards.items = append(s.forwards.items, item)
		if enabled {
			s.startForward(item)
		}
		// 200 rather than the daemon's 201: write() sets X-HX-Revision after fn, which a written status would freeze
		s.publish("forwards", s.forwards.list())
		return item, true
	}))
	m.HandleFunc("PUT "+p+"/{id}", s.write(func(w http.ResponseWriter, r *http.Request, b obj) (any, bool) {
		_, item := s.forwards.find(r.PathValue("id"))
		if item == nil {
			writeErr(w, 404, "not_found", "port forward not found")
			return nil, false
		}
		in, ok := s.forwardInput(w, b, r.PathValue("id"))
		if !ok {
			return nil, false
		}
		wasOn := item["enabled"] == true
		for k, v := range in {
			item[k] = v
		}
		if on, set := b["enabled"].(bool); set {
			item["enabled"] = on
		}
		item["localAddress"] = fmt.Sprintf("%s:%d", item["localHost"], item["localPort"])
		item["updatedAt"] = time.Now().UTC().Format(time.RFC3339)
		if item["enabled"] == true {
			s.startForward(item) // switched on, or the command line may have changed: ssh (re)starts
		} else if wasOn {
			item["status"] = obj{"state": "stopped", "healthy": false, "lastError": "", "since": time.Now().UTC().Format(time.RFC3339), "restarts": 0}
		}
		s.publish("forwards", s.forwards.list())
		return item, true
	}))
	m.HandleFunc("DELETE "+p+"/{id}", s.write(func(w http.ResponseWriter, r *http.Request, _ obj) (any, bool) {
		i, item := s.forwards.find(r.PathValue("id"))
		if item == nil {
			writeErr(w, 404, "not_found", "port forward not found")
			return nil, false
		}
		s.forwards.items = append(s.forwards.items[:i], s.forwards.items[i+1:]...)
		s.publish("forwards", s.forwards.list())
		return obj{}, true
	}))
	m.HandleFunc("POST "+p+"/{id}/restart", s.write(func(w http.ResponseWriter, r *http.Request, _ obj) (any, bool) {
		_, item := s.forwards.find(r.PathValue("id"))
		if item == nil {
			writeErr(w, 404, "not_found", "port forward not found")
			return nil, false
		}
		if item["enabled"] != true {
			writeErr(w, 400, "invalid_request", "invalid port forward: forward is disabled")
			return nil, false
		}
		s.startForward(item)
		s.publish("forwards", s.forwards.list())
		return item, false
	}))
	s.forwardUnitRoutes(m, p)
}

func (s *server) forwardUnitRoutes(m *http.ServeMux, p string) {
	m.HandleFunc("POST "+p+"/import-systemd", s.write(func(http.ResponseWriter, *http.Request, obj) (any, bool) {
		actionable := 0
		for _, u := range s.forwards.units {
			if u["supported"] == true && (u["active"] == true || u["unitEnabled"] == true) {
				actionable++
			}
		}
		units := make([]obj, len(s.forwards.units))
		copy(units, s.forwards.units)
		return obj{"actionable": actionable, "candidates": units}, false
	}))
	m.HandleFunc("POST "+p+"/adopt-systemd", s.write(func(w http.ResponseWriter, _ *http.Request, b obj) (any, bool) {
		names, _ := b["units"].([]any)
		results, adopted := []obj{}, false
		for _, n := range names {
			unit, _ := n.(string)
			idx := -1
			for i, u := range s.forwards.units {
				if u["unit"] == unit {
					idx = i
				}
			}
			switch {
			case idx < 0:
				results = append(results, obj{"unit": unit, "ok": false, "error": "unit not found"})
			case unit == "pg-tunnel.service": // shows the rollback: ssh never got the port up
				results = append(results, obj{"unit": unit, "ok": false, "rolledBack": true,
					"error": "port forward did not reach running within 20s: Permission denied (publickey)"})
			default:
				u := s.forwards.units[idx]
				s.forwards.seq++
				item := forwardItem(fmt.Sprintf("pf_adopt%d", s.forwards.seq), u["name"].(string), u["target"].(string), u["localPort"].(int),
					"127.0.0.1", u["remotePort"].(int), true, unit, time.Now().UTC())
				item["note"] = "接管自 systemd 用户单元 " + unit
				s.forwards.items = append(s.forwards.items, item)
				s.startForward(item)
				s.forwards.units = append(s.forwards.units[:idx], s.forwards.units[idx+1:]...)
				results = append(results, obj{"unit": unit, "ok": true, "forwardId": item["id"]})
				adopted = true
			}
		}
		s.publish("forwards", s.forwards.list())
		return obj{"results": results}, adopted
	}))
	m.HandleFunc("POST "+p+"/{id}/release-systemd", s.write(func(w http.ResponseWriter, r *http.Request, _ obj) (any, bool) {
		i, item := s.forwards.find(r.PathValue("id"))
		if item == nil {
			writeErr(w, 404, "not_found", "port forward not found")
			return nil, false
		}
		unit, _ := item["adoptedUnit"].(string)
		if unit == "" {
			writeErr(w, 400, "invalid_request", "invalid port forward: forward was not adopted from a systemd unit")
			return nil, false
		}
		s.forwards.items = append(s.forwards.items[:i], s.forwards.items[i+1:]...)
		s.forwards.units = append(s.forwards.units, unitCandidate(unit, item["target"].(string), item["localPort"].(int),
			item["remotePort"].(int), true, true, ""))
		s.publish("forwards", s.forwards.list())
		return obj{}, true
	}))
}

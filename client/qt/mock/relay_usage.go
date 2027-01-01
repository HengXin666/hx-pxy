package main

import (
	"fmt"
	"net/http"
	"time"
)

// ---- 最近使用 (CLIENT_API §3.10.2), faked: the owner's 中转 page after the upgrade. Dedicated services are counted
// since they were made; the shared-inbound members only since the upgrade two days ago, so the old pq79xx batch
// reads 从未 (记账 2 天) and is not yet "30 天未用". Deleting re-checks the daemon's rule and drops the rows. ----

type usageFake struct {
	lastUsed time.Duration // ago; 0 = never
	tracked  time.Duration // ago
	up, down int64
	conns    int64
	active   int64
	users    []obj // consumers: programs (or LAN addresses) that dialed it since the daemon started (#245)
}

const upgradeAgo = 2 * 24 * time.Hour

func (r *relay) addUsageRows() {
	for i := 0; i < 8; i++ {
		id := fmt.Sprintf("l_pq%02d", i)
		name := fmt.Sprintf("pq79%02d", 60+i)
		r.listeners = append(r.listeners, obj{"id": id, "name": name, "kind": "mixed", "bind_address": "0.0.0.0", "port": 7890,
			"proxy_group_id": "grp_2", "auth_configured": true, "transport": obj{"type": ""}, "public_endpoint": obj{"host": "", "port": 0, "tls": false},
			"share_path": "/sub/tok" + id, "shared_inbound": "standard", "enabled": true, "version": 1})
		r.creds[id] = [2]string{name, "k3y-" + name}
	}
	for i, name := range []string{"harklane-01", "harklane-02"} {
		id := fmt.Sprintf("l_hl%d", i)
		r.listeners = append(r.listeners, obj{"id": id, "name": name, "kind": "socks", "bind_address": "127.0.0.1", "port": 20201 + i,
			"proxy_group_id": "grp_1", "auth_configured": true, "transport": obj{"type": ""}, "public_endpoint": obj{"host": "", "port": 0, "tls": false},
			"share_path": "/sub/tok" + id, "enabled": true, "version": 1})
		r.creds[id] = [2]string{name, "k3y-" + name}
	}
	day := 24 * time.Hour
	r.usage = map[string]usageFake{
		"l_1":   {lastUsed: 3 * time.Hour, tracked: 90 * day, up: 820 << 20, down: 6 << 30, conns: 18420, active: 4},
		"l_2":   {lastUsed: 3 * day, tracked: 90 * day, up: 12 << 20, down: 340 << 20, conns: 912},
		"l_3":   {lastUsed: 41 * day, tracked: 120 * day, up: 1 << 20, down: 4 << 20, conns: 37},
		"l_4":   {tracked: 60 * day},
		"l_5":   {lastUsed: 20 * time.Minute, tracked: upgradeAgo, up: 3 << 20, down: 88 << 20, conns: 210, active: 2},
		"l_6":   {lastUsed: 26 * time.Hour, tracked: upgradeAgo, up: 200 << 10, down: 3 << 20, conns: 12},
		"l_7":   {lastUsed: 5 * time.Hour, tracked: 30 * day, up: 4 << 20, down: 120 << 20, conns: 300},
		"l_hl0": {lastUsed: 52 * day, tracked: 140 * day, up: 2 << 20, down: 9 << 20, conns: 66},
		"l_hl1": {tracked: 140 * day},
	}
	seen := func(ago time.Duration) string { return time.Now().Add(-ago).UTC().Format(time.RFC3339) }
	u := r.usage["l_1"]
	u.users = []obj{
		{"key": "/usr/bin/claude", "process": "claude", "process_path": "/usr/bin/claude", "connections": 812, "active": 3, "last_seen": seen(0)},
		{"key": "/usr/bin/curl", "process": "curl", "process_path": "/usr/bin/curl", "connections": 14, "active": 1, "last_seen": seen(time.Minute)},
	}
	r.usage["l_1"] = u
	u = r.usage["l_7"]
	u.users = []obj{{"key": "ip:172.17.0.4", "source_ip": "172.17.0.4", "connections": 40, "active": 0, "last_seen": seen(5 * time.Hour)}}
	r.usage["l_7"] = u
	u = r.usage["l_2"]
	u.users = []obj{{"key": "/usr/bin/python3.13", "process": "python3.13", "process_path": "/usr/bin/python3.13", "connections": 9, "active": 0, "last_seen": seen(3 * 24 * time.Hour)}}
	r.usage["l_2"] = u
	for i := 0; i < 8; i++ {
		r.usage[fmt.Sprintf("l_pq%02d", i)] = usageFake{tracked: upgradeAgo}
	}
	r.usage["l_pq03"] = usageFake{lastUsed: 9 * time.Hour, tracked: upgradeAgo, up: 30 << 10, down: 900 << 10, conns: 4}
}

func (u usageFake) unused(idleDays int) bool {
	window := time.Duration(idleDays) * 24 * time.Hour
	if u.active > 0 || u.tracked < window {
		return false
	}
	return u.lastUsed == 0 || (idleDays > 0 && u.lastUsed > window)
}

func (s *server) relayUsageRoutes(m *http.ServeMux, locked func(func(http.ResponseWriter, *http.Request)) http.HandlerFunc) {
	r := s.relay
	stamp := func(ago time.Duration) any {
		if ago == 0 {
			return nil
		}
		return time.Now().Add(-ago).UTC().Format(time.RFC3339)
	}
	m.HandleFunc("GET "+prefix+"/listeners/usage", locked(func(w http.ResponseWriter, _ *http.Request) {
		items := []obj{}
		for _, l := range r.listeners {
			u := r.usage[l["id"].(string)]
			if u.tracked == 0 {
				u.tracked = 7 * 24 * time.Hour
			}
			items = append(items, obj{"listener_id": l["id"], "upload_bytes": u.up, "download_bytes": u.down, "connections": u.conns,
				"active_connections": u.active, "last_used_at": stamp(u.lastUsed), "tracked_since": stamp(u.tracked), "consumers": orEmpty(u.users)})
		}
		writeJSON(w, obj{"shared_member_tracked_since": stamp(upgradeAgo), "items": items})
	}))
	m.HandleFunc("POST "+prefix+"/listeners/unused/delete", locked(func(w http.ResponseWriter, q *http.Request) {
		body := decode(q)
		ids, _ := body["ids"].([]any)
		days, ok := body["idle_days"].(float64)
		if len(ids) == 0 || !ok {
			writeErr(w, 400, "invalid_request", "ids and idle_days are required")
			return
		}
		for _, id := range ids {
			l := r.find(fmt.Sprint(id))
			if l == nil || l["shared_inbound_aggregate"] == true || !r.usage[fmt.Sprint(id)].unused(int(days)) {
				writeErr(w, 422, "validation_failed", fmt.Sprintf("invalid listener: listener %v was used in the last %d days", id, int(days)))
				return
			}
		}
		drop := map[string]bool{}
		deleted := []obj{}
		for _, id := range ids {
			drop[fmt.Sprint(id)] = true
			deleted = append(deleted, obj{"listener_id": id})
		}
		kept := r.listeners[:0]
		for _, l := range r.listeners {
			if !drop[l["id"].(string)] {
				kept = append(kept, l)
			}
		}
		r.listeners = kept
		writeJSON(w, obj{"items": deleted})
	}))
}

func orEmpty(users []obj) []obj {
	if users == nil {
		return []obj{}
	}
	return users
}

package main

import (
	"fmt"
	"net"
	"net/http"
	"regexp"
	"strings"
)

// ---- /api/v1 server routes of the 中转 dialogs: proxy-service create / edit, entry tenant create / edit ----
// Like the daemon: credentials are write-only (auth_configured only), a stale version is 409, a non-loopback
// listener without auth or a one-node group is 422, and a tenant's secret comes back once on create.

var tenantName = regexp.MustCompile(`^[A-Za-z0-9_]{1,64}$`)

func sub(body obj, key string) obj { v, _ := body[key].(map[string]any); return obj(v) }

func advancedKind(kind string) bool { return kind == "vless" || kind == "vmess" || kind == "trojan" }

// listenerProblem checks the listener part of a proxy-service write.
func listenerProblem(l obj, auth bool) string {
	kind := str(l, "kind")
	if !strings.Contains(" mixed http socks vless vmess trojan ", " "+kind+" ") {
		return "listener kind is unsupported"
	}
	if ip := net.ParseIP(str(l, "bind_address")); ip == nil || (!ip.IsLoopback() && !auth) {
		return "non-loopback listeners require username/password authentication"
	}
	if advancedKind(kind) {
		if str(sub(l, "public_endpoint"), "host") == "" || !strings.HasPrefix(str(sub(l, "transport"), "ws_path"), "/") {
			return "websocket listeners need a public host and a ws_path"
		}
	}
	return ""
}

func (s *server) relayEditRoutes(m *http.ServeMux, locked func(func(http.ResponseWriter, *http.Request)) http.HandlerFunc) {
	r, p := s.relay, s.pool
	invalid := func(w http.ResponseWriter, msg string) {
		writeErr(w, 422, "validation_failed", "invalid proxy service: "+msg)
	}
	usernameTaken := func(name, except string) bool {
		for id, c := range r.creds {
			if id != except && c[0] == name && r.find(id)["shared_inbound"] != nil {
				return true
			}
		}
		return false
	}
	m.HandleFunc("POST "+serverPrefix+"/proxy-services", locked(func(w http.ResponseWriter, q *http.Request) {
		body := decode(q)
		l := sub(body, "listener")
		auth := sub(l, "auth")
		if msg := listenerProblem(l, auth != nil); msg != "" {
			invalid(w, msg)
			return
		}
		shared := sub(r.settings, "shared_inbound")["mode"] == "shared"
		if auth != nil && shared && usernameTaken(str(auth, "username"), "") {
			writeErr(w, 409, "shared_inbound_username_taken", "shared inbound username is already used")
			return
		}
		groupID, nodeID := str(l, "proxy_group_id"), str(l, "node_id")
		var group obj
		switch {
		case groupID != "" || nodeID != "":
			if body["name"] != nil || body["strategy"] != nil || body["source_spec"] != nil {
				invalid(w, "a reused group or a pinned node takes no group fields")
				return
			}
			if groupID != "" {
				if group = p.group(groupID); group == nil || group["enabled"] != true {
					invalid(w, "proxy group is missing or disabled")
					return
				}
			} else {
				group = p.groups[0] // the anchor a pinned listener's NOT NULL column points at
			}
		default:
			name, spec := str(body, "name"), sub(body, "source_spec")
			if name == "" || spec == nil {
				invalid(w, "name and source_spec are required")
				return
			}
			if ids, _ := spec["node_ids"].([]any); len(ids) == 1 {
				invalid(w, "a proxy group of one node is a handle, not a selection; pin the node instead")
				return
			}
			for _, g := range p.groups {
				if g["name"] == name {
					writeErr(w, 409, "conflict", "resource changed or conflicts with existing configuration")
					return
				}
			}
			p.seq++
			group = obj{"id": fmt.Sprintf("grp_svc%d", p.seq), "name": name, "type": "custom", "strategy": str(body, "strategy"),
				"enabled": true, "version": 1, "empty_behavior": str(body, "empty_behavior"), "source_spec": spec}
			p.groups = append(p.groups, group)
		}
		r.seq++
		id := fmt.Sprintf("l_svc%d", r.seq)
		out := obj{"id": id, "name": str(l, "name"), "kind": str(l, "kind"), "bind_address": str(l, "bind_address"), "port": num(l, "port"),
			"proxy_group_id": group["id"], "auth_configured": auth != nil, "transport": sub(l, "transport"), "public_endpoint": sub(l, "public_endpoint"),
			"share_path": "/sub/tok" + id, "enabled": true, "version": 1}
		if nodeID != "" {
			out["node_id"] = nodeID
		}
		if shared && !advancedKind(str(l, "kind")) {
			out["shared_inbound"] = "standard"
		}
		if auth != nil {
			r.creds[id] = [2]string{str(auth, "username"), str(auth, "password")}
		}
		r.listeners = append(r.listeners, out)
		w.WriteHeader(http.StatusCreated)
		writeJSON(w, obj{"group": group, "listener": out})
	}))
	m.HandleFunc("PUT "+serverPrefix+"/proxy-services/{id}", locked(func(w http.ResponseWriter, q *http.Request) {
		body := decode(q)
		gid := q.PathValue("id")
		if b := str(body, "group_id"); b != "" && b != gid {
			writeErr(w, 400, "invalid_request", "group_id does not match the path")
			return
		}
		g, l := p.group(gid), r.find(str(body, "listener_id"))
		if g == nil || l == nil {
			writeErr(w, 404, "not_found", "resource not found")
			return
		}
		if l["proxy_group_id"] != gid {
			writeErr(w, 400, "invalid_request", "listener does not belong to this service")
			return
		}
		if num(body, "group_version") != g["version"].(int) || num(body, "listener_version") != l["version"].(int) {
			writeErr(w, 409, "conflict", "resource changed or conflicts with existing configuration")
			return
		}
		nl := sub(body, "listener")
		auth := sub(nl, "auth")
		hasAuth := auth != nil || (l["auth_configured"] == true && nl["clear_auth"] != true)
		if msg := listenerProblem(nl, hasAuth); msg != "" {
			invalid(w, msg)
			return
		}
		if str(body, "name") == "" {
			invalid(w, "name is required")
			return
		}
		g["name"], g["strategy"], g["source_spec"], g["empty_behavior"] = str(body, "name"), str(body, "strategy"), sub(body, "source_spec"), str(body, "empty_behavior")
		g["version"] = g["version"].(int) + 1
		for _, k := range []string{"name", "kind", "bind_address"} {
			l[k] = str(nl, k)
		}
		l["port"], l["transport"], l["public_endpoint"], l["enabled"] = num(nl, "port"), sub(nl, "transport"), sub(nl, "public_endpoint"), nl["enabled"] != false
		id := l["id"].(string)
		if auth != nil {
			r.creds[id] = [2]string{str(auth, "username"), str(auth, "password")}
		} else if nl["clear_auth"] == true {
			delete(r.creds, id)
		}
		l["auth_configured"] = hasAuth
		if n := str(nl, "node_id"); n != "" {
			l["node_id"] = n
		}
		l["version"] = l["version"].(int) + 1
		writeJSON(w, obj{"group": g, "listener": l})
	}))
	m.HandleFunc("POST "+serverPrefix+"/entry/tenants", locked(func(w http.ResponseWriter, q *http.Request) {
		body := decode(q)
		name := str(body, "name")
		if !tenantName.MatchString(name) {
			writeErr(w, 422, "invalid_tenant", "invalid tenant: name must be 1..64 letters, digits or underscore")
			return
		}
		for _, t := range r.tenants {
			if t["name"] == name {
				writeErr(w, 409, "conflict", "tenant name already exists")
				return
			}
		}
		pools, msg := tenantPools(body["pools"])
		if msg != "" {
			writeErr(w, 422, "invalid_tenant", msg)
			return
		}
		r.seq++
		t := obj{"id": fmt.Sprintf("t_new%d", r.seq), "name": name, "pools": pools, "resi_quota_bytes": int64(num(body, "resi_quota_bytes")),
			"resi_used_bytes": 0, "total_bytes": 0, "enabled": body["enabled"] != false, "note": str(body, "note"), "version": 1}
		r.tenants = append(r.tenants, t)
		out := obj{"secret": fmt.Sprintf("Nw%04dHx7rW2mPa9", r.seq)}
		for k, v := range t {
			out[k] = v
		}
		w.WriteHeader(http.StatusCreated)
		writeJSON(w, out)
	}))
}

// tenantPools normalizes pools like entry.normalizePools: empty is sub + subresi, group or group:<name> grants groups.
func tenantPools(v any) ([]string, string) {
	raw, _ := v.([]any)
	if len(raw) == 0 {
		return []string{"sub", "subresi"}, ""
	}
	out := []string{}
	for _, x := range raw {
		pool := strings.TrimSpace(fmt.Sprint(x))
		if name, ok := strings.CutPrefix(pool, "group:"); ok && strings.TrimSpace(name) == "" {
			return nil, "invalid tenant: empty group name"
		} else if !ok && !strings.Contains(" resi subresi sub direct group ", " "+strings.ToLower(pool)+" ") {
			return nil, fmt.Sprintf("invalid tenant: pool %q, supported: resi, subresi, sub, direct, group", pool)
		}
		out = append(out, pool)
	}
	return out, ""
}

package main

import (
	"fmt"
	"net/http"
	"time"
)

// ---- /api/v1 server routes: egress interface, site aliases, residential providers and channels ----

func (p *pool) seedMisc() {
	p.rules = obj{"rule_sets": []obj{
		{"id": "streaming", "name": "流媒体", "enabled": true, "priority": 10,
			"rules":  []obj{{"type": "domain_suffix", "value": "netflix.com"}, {"type": "domain_suffix", "value": "nflxvideo.net"}, {"type": "geosite", "value": "disney"}},
			"routes": []obj{{"proxy_group_id": "grp_1", "action": obj{"type": "proxy_group", "proxy_group_id": "grp_2"}}}},
		{"id": "ads", "name": "广告", "enabled": true, "priority": 20,
			"rules":  []obj{{"type": "geosite", "value": "category-ads-all"}},
			"routes": []obj{{"proxy_group_id": "grp_1", "action": obj{"type": "reject"}}, {"proxy_group_id": "grp_3", "action": obj{"type": "reject"}}}},
		{"id": "lan", "name": "内网服务", "enabled": false, "priority": 30,
			"rules": []obj{{"type": "ip_cidr", "value": "10.0.0.0/8"}, {"type": "domain_suffix", "value": "corp.example"}}},
	}}
	p.provs = []obj{
		{"id": "rp_1", "name": "BestProxy 美国", "vendor": "bestproxy", "protocol": "socks5", "gateway_host": "gw.bestproxy.example", "gateway_port": 1080,
			"rotation_mode": "session-template", "username_template": "{user}-country-{region}-session-{session}", "session_ttl_seconds": 600,
			"default_region_mode": "fixed", "default_region": "us", "max_concurrent_sessions": 10,
			"session_expiry_policy": "rotate", "credentials_configured": true, "enabled": true, "version": 3, "upstream_proxy_group_id": "grp_1"},
		{"id": "rp_2", "name": "CF Worker 池", "vendor": "cf-worker", "protocol": "vless", "rotation_mode": "cf-worker", "worker_url_configured": true,
			"default_region_mode": "application-random", "default_random_regions": []string{"jp", "sg", "us"}, "max_concurrent_sessions": 4,
			"session_expiry_policy": "expire", "credentials_configured": false, "enabled": true, "version": 1},
	}
	p.channels = []obj{
		{"id": "rc_1", "name": "美国住宅 · 粘滞", "provider_id": "rp_1", "providers": []obj{{"name": "BestProxy 美国"}}, "mode": "sticky",
			"region_mode": "fixed", "region": "us", "endpoint": obj{"kind": "vless", "bind_address": "127.0.0.1", "port": 30101},
			"public_endpoint": obj{"host": "res.example.com", "port": 443}, "session_count": 4, "active_session_count": 3,
			"last_exit_ip": "198.51.100.77", "rotate_count": 12, "proxy_group_id": "grp_2", "enabled": true, "version": 2},
		{"id": "rc_2", "name": "亚洲随机", "provider_id": "rp_2", "provider_name": "CF Worker 池", "mode": "passthrough",
			"region_mode": "application-random", "random_regions": []string{"jp", "sg"}, "endpoint": obj{"kind": "mixed", "bind_address": "127.0.0.1", "port": 30102},
			"public_endpoint": obj{}, "session_count": 0, "active_session_count": 1, "rotate_count": 0, "proxy_group_id": "grp_4", "enabled": false, "version": 1},
	}
}

func (s *server) poolMiscRoutes(m *http.ServeMux, locked func(func(http.ResponseWriter, *http.Request)) http.HandlerFunc) {
	p := s.pool
	m.HandleFunc("GET "+serverPrefix+"/dataplane/status", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, obj{"available": true, "running": true, "state": "running", "egress_interface": "wlp2s0", "listener_count": 3, "proxy_count": 7})
	})
	m.HandleFunc("GET "+serverPrefix+"/system/network/inspect", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, obj{"ipv4_forwarding": true, "tun_available": true, "interfaces": []obj{
			{"name": "enp3s0", "kind": "host", "up": false, "addresses": []string{}},
			{"name": "wlp2s0", "kind": "host", "up": true, "addresses": []string{"192.168.31.24/24", "fe80::8a3c:1cff:fe2b:9d10/64"}},
			{"name": "docker0", "kind": "docker", "up": true, "addresses": []string{"172.17.0.1/16"}},
			{"name": "Meta", "kind": "tun", "up": true, "addresses": []string{"198.18.0.1/30"}},
		}})
	})
	m.HandleFunc("GET "+serverPrefix+"/routing-rules", locked(func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, p.rules) }))
	m.HandleFunc("PUT "+serverPrefix+"/routing-rules", locked(func(w http.ResponseWriter, r *http.Request) {
		body := decode(r)
		if sets, ok := body["rule_sets"].([]any); ok {
			p.rules = obj{"rule_sets": sets}
		}
		writeJSON(w, p.rules)
	}))
	m.HandleFunc("GET "+serverPrefix+"/residential/providers", locked(func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, obj{"items": p.provs}) }))
	m.HandleFunc("GET "+serverPrefix+"/residential/channels", locked(func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, obj{"items": p.channels}) }))
	m.HandleFunc("POST "+serverPrefix+"/residential/providers/{id}/test", func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(600 * time.Millisecond)
		if r.PathValue("id") == "rp_2" {
			writeJSON(w, obj{"success": false, "error": "worker answered 403"})
			return
		}
		writeJSON(w, obj{"success": true, "exit_ip": "198.51.100.91", "latency_ms": 412})
	})
	m.HandleFunc("POST "+serverPrefix+"/residential/channels/{id}/rotate", locked(func(w http.ResponseWriter, r *http.Request) {
		for _, c := range p.channels {
			if c["id"] == r.PathValue("id") {
				c["rotate_count"] = c["rotate_count"].(int) + 1
				c["last_exit_ip"] = fmt.Sprintf("198.51.100.%d", 100+c["rotate_count"].(int))
				writeJSON(w, obj{"channel_id": c["id"], "session_index": 0, "pool_size": 4, "exit_ip": c["last_exit_ip"], "latency_ms": 288,
					"rotated_at": time.Now().UTC().Format(time.RFC3339), "pool_refreshed": false})
				return
			}
		}
		writeErr(w, 404, "not_found", "channel not found")
	}))
	del := func(list *[]obj) http.HandlerFunc {
		return locked(func(w http.ResponseWriter, r *http.Request) {
			for i, x := range *list {
				if x["id"] == r.PathValue("id") {
					*list = append((*list)[:i], (*list)[i+1:]...)
					w.WriteHeader(http.StatusNoContent)
					return
				}
			}
			writeErr(w, 404, "not_found", "not found")
		})
	}
	m.HandleFunc("DELETE "+serverPrefix+"/residential/providers/{id}", del(&p.provs))
	m.HandleFunc("DELETE "+serverPrefix+"/residential/channels/{id}", del(&p.channels))
}

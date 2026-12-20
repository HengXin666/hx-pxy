package main

import (
	"fmt"
	"net/http"
	"strings"
)

// ---- /api/v1/residential: presets, provider and channel create / edit (the 住宅 dialogs) ----
// Secrets (credentials, api_url, worker_url, api_proxy_url) are write-only like the daemon's: a write turns the
// *_configured flag on and the value is dropped; a PUT without them keeps the flag.

var mockPresets = obj{
	"items": []obj{
		{"vendor": "bestproxy", "label": "BestProxy", "protocol": "http", "gateway_host": "proxy.bestproxy.com", "gateway_port": 2312,
			"username_template": "{user}_area-{region}_life-{ttl}_session-{session}", "rotation_mode": "session-template",
			"session_ttl_seconds": 60, "pool_size": 0, "verified": true},
		{"vendor": "generic-sticky", "label": "通用 · 粘滞会话网关", "protocol": "http", "gateway_host": "", "gateway_port": 0,
			"username_template": "{user}-session-{session}", "rotation_mode": "session-template", "session_ttl_seconds": 600, "pool_size": 0, "verified": false},
		{"vendor": "bestproxy-api", "label": "BestProxy · API 提取", "protocol": "http", "gateway_host": "", "gateway_port": 0,
			"username_template": "", "rotation_mode": "api-list", "session_ttl_seconds": 60, "pool_size": 0, "verified": true},
		{"vendor": "bpb-panel", "label": "BPB-Worker-Panel · Cloudflare Worker", "protocol": "vless", "gateway_host": "", "gateway_port": 0,
			"username_template": "", "rotation_mode": "cf-worker", "session_ttl_seconds": 0, "pool_size": 0, "verified": true},
	},
	"placeholders": []string{"{user}", "{session}", "{region}", "{country}", "{city}", "{ttl}"}, "protocols": []string{"http", "https", "socks5"},
	"worker_protocols": []string{"vless", "trojan"}, "rotation_modes": []string{"session-template", "per-request", "api-list", "cf-worker", "hx-cf-wspxy"},
	"region_modes": []string{"fixed", "application-random"}, "exit_ip_default": "https://api.ipify.org?format=json",
}

func str(body obj, key string) string { v, _ := body[key].(string); return strings.TrimSpace(v) }
func num(body obj, key string) int    { v, _ := body[key].(float64); return int(v) }

// providerFrom validates a provider write like residential.normalizeProvider and applies it to p.
func providerFrom(p obj, body obj, create bool) string {
	mode := str(body, "rotation_mode")
	fetch := mode == "api-list" || mode == "cf-worker" || mode == "hx-cf-wspxy"
	switch {
	case str(body, "name") == "":
		return "name is required"
	case !strings.Contains(" session-template per-request api-list cf-worker hx-cf-wspxy ", " "+mode+" "):
		return "rotation_mode is unsupported"
	case mode == "cf-worker" && str(body, "protocol") != "vless" && str(body, "protocol") != "trojan":
		return "cf-worker protocol must be vless or trojan"
	case mode != "cf-worker" && !strings.Contains(" http https socks5 ", " "+str(body, "protocol")+" "):
		return "protocol must be one of http, https, socks5"
	case !fetch && (str(body, "gateway_host") == "" || num(body, "gateway_port") < 1 || num(body, "gateway_port") > 65535):
		return "gateway host and port are required"
	}
	creds, _ := body["credentials"].(map[string]any)
	if creds != nil && (creds["username"] == "" || creds["password"] == "") {
		return "credentials need username and password"
	}
	if create && !fetch && creds == nil {
		return "credentials are required"
	}
	if create && (mode == "api-list" || mode == "hx-cf-wspxy") && str(body, "api_url") == "" {
		return "api_url is required"
	}
	if create && mode == "cf-worker" && str(body, "worker_url") == "" {
		return "worker_url is required"
	}
	for _, k := range []string{"name", "vendor", "protocol", "gateway_host", "username_template", "rotation_mode", "session_expiry_policy",
		"default_region_mode", "default_region", "upstream_proxy_group_id"} {
		p[k] = str(body, k)
	}
	p["gateway_port"], p["session_ttl_seconds"], p["max_concurrent_sessions"] = num(body, "gateway_port"), num(body, "session_ttl_seconds"), num(body, "max_concurrent_sessions")
	p["default_random_regions"] = body["default_random_regions"]
	p["enabled"] = body["enabled"] != false
	flag := func(key, set string) {
		if str(body, key) != "" || (key == "credentials" && creds != nil) {
			p[set] = true
		} else if create {
			p[set] = false
		}
	}
	flag("credentials", "credentials_configured")
	flag("api_url", "api_url_configured")
	flag("worker_url", "worker_url_configured")
	flag("api_proxy_url", "api_proxy_configured")
	return ""
}

func (s *server) residentialEditRoutes(m *http.ServeMux, locked func(func(http.ResponseWriter, *http.Request)) http.HandlerFunc) {
	p := s.pool
	find := func(list []obj, id string) obj {
		for _, x := range list {
			if x["id"] == id {
				return x
			}
		}
		return nil
	}
	m.HandleFunc("GET "+serverPrefix+"/residential/presets", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, mockPresets) })
	m.HandleFunc("POST "+serverPrefix+"/residential/providers", locked(func(w http.ResponseWriter, r *http.Request) {
		p.seq++
		prov := obj{"id": fmt.Sprintf("rp_new%d", p.seq), "version": 1}
		if msg := providerFrom(prov, decode(r), true); msg != "" {
			writeErr(w, 422, "validation_failed", "invalid residential configuration: "+msg)
			return
		}
		p.provs = append(p.provs, prov)
		w.WriteHeader(http.StatusCreated)
		writeJSON(w, prov)
	}))
	m.HandleFunc("PUT "+serverPrefix+"/residential/providers/{id}", locked(func(w http.ResponseWriter, r *http.Request) {
		prov := find(p.provs, r.PathValue("id"))
		if prov == nil {
			writeErr(w, 404, "not_found", "resource not found")
			return
		}
		body := decode(r)
		if num(body, "version") != prov["version"].(int) {
			writeErr(w, 409, "conflict", "resource changed or conflicts with existing configuration")
			return
		}
		next := obj{}
		for k, v := range prov {
			next[k] = v
		}
		if msg := providerFrom(next, body, false); msg != "" {
			writeErr(w, 422, "validation_failed", "invalid residential configuration: "+msg)
			return
		}
		next["version"] = prov["version"].(int) + 1
		for k, v := range next {
			prov[k] = v
		}
		writeJSON(w, prov)
	}))
	m.HandleFunc("POST "+serverPrefix+"/residential/channels", locked(func(w http.ResponseWriter, r *http.Request) {
		body := decode(r)
		prov := find(p.provs, str(body, "provider_id"))
		mode, proto := str(body, "mode"), str(body, "protocol")
		host, _ := body["public_endpoint"].(map[string]any)
		switch {
		case str(body, "name") == "" || prov == nil:
			writeErr(w, 422, "validation_failed", "invalid residential configuration: name and provider_id are required")
			return
		case mode != "sticky" && mode != "passthrough", proto != "vless" && proto != "vmess" && proto != "trojan":
			writeErr(w, 422, "validation_failed", "invalid residential configuration: mode or protocol is unsupported")
			return
		case mode == "sticky" && num(body, "session_count") < 1:
			writeErr(w, 422, "validation_failed", "invalid residential configuration: sticky channels need session_count >= 1")
			return
		case host == nil || strings.TrimSpace(fmt.Sprint(host["host"])) == "":
			writeErr(w, 422, "validation_failed", "invalid residential configuration: public_endpoint.host is required")
			return
		}
		p.seq++
		c := obj{"id": fmt.Sprintf("rc_new%d", p.seq), "name": str(body, "name"), "provider_id": prov["id"], "provider_name": prov["name"],
			"mode": mode, "region_mode": str(body, "region_mode"), "region": str(body, "region"), "random_regions": body["random_regions"],
			"endpoint": obj{"kind": proto, "bind_address": "127.0.0.1", "port": 30100 + p.seq}, "public_endpoint": obj{"host": host["host"], "port": 443, "tls": true},
			"session_count": num(body, "session_count"), "idle_release_seconds": num(body, "idle_release_seconds"), "preallocate": body["preallocate"] == true,
			"active_session_count": 0, "rotate_count": 0, "enabled": body["enabled"] != false, "version": 1}
		p.channels = append(p.channels, c)
		w.WriteHeader(http.StatusCreated)
		writeJSON(w, c)
	}))
	m.HandleFunc("PUT "+serverPrefix+"/residential/channels/{id}", locked(func(w http.ResponseWriter, r *http.Request) {
		c := find(p.channels, r.PathValue("id"))
		if c == nil {
			writeErr(w, 404, "not_found", "resource not found")
			return
		}
		body := decode(r)
		if num(body, "version") != c["version"].(int) {
			writeErr(w, 409, "conflict", "resource changed or conflicts with existing configuration")
			return
		}
		if str(body, "name") == "" || (c["mode"] == "sticky" && body["session_count"] != nil && num(body, "session_count") < 1) {
			writeErr(w, 422, "validation_failed", "invalid residential configuration: name or session_count is invalid")
			return
		}
		c["name"], c["region_mode"], c["region"], c["random_regions"] = str(body, "name"), str(body, "region_mode"), str(body, "region"), body["random_regions"]
		c["enabled"] = body["enabled"] == true
		for _, k := range []string{"session_count", "idle_release_seconds"} {
			if body[k] != nil {
				c[k] = num(body, k)
			}
		}
		if v, ok := body["preallocate"].(bool); ok {
			c["preallocate"] = v
		}
		if ep, ok := body["public_endpoint"].(map[string]any); ok {
			c["public_endpoint"] = obj{"host": ep["host"], "port": 443, "tls": true}
		}
		c["version"] = c["version"].(int) + 1
		writeJSON(w, c)
	}))
}

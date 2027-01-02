package main

import (
	"encoding/json"
	"net/http"
	"time"
)

// IP 验货 (CLIENT_API §3.12), faked: a run finishes at once and every node gets one canned report, a datacenter
// exit with two guest blocks, so the dialog shows both verdicts, the findings and a skipped source

func (s *server) ipAuditRoutes(m *http.ServeMux) {
	s.ipAutoRoutes(m)
	m.HandleFunc("POST "+prefix+"/ip-audit/runs", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Group   string   `json:"group"`
			Proxies []string `json:"proxies"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		nodes := body.Proxies
		s.mu.Lock()
		for _, g := range s.groups {
			if g.Name == body.Group {
				nodes = append(nodes, g.All...)
			}
		}
		s.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(auditRun(nodes))
	})
	m.HandleFunc("GET "+prefix+"/ip-audit/runs/{id}", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, auditRun(nil)) })
	m.HandleFunc("DELETE "+prefix+"/ip-audit/runs/{id}", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, auditRun(nil)) })
	m.HandleFunc("GET "+prefix+"/ip-audit", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, []obj{}) })
	m.HandleFunc("GET "+prefix+"/ip-audit/report", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, auditReport(r.URL.Query().Get("node")))
	})
	// which keys are set, write-only like hx-pxyd: PUT sets non-empty fields, clear removes, the key never comes back
	m.HandleFunc("GET "+prefix+"/ip-audit/keys", s.read(func(*http.Request) any { return s.auditKeysView() }))
	m.HandleFunc("PUT "+prefix+"/ip-audit/keys", s.write(func(_ http.ResponseWriter, _ *http.Request, b obj) (any, bool) {
		if s.auditKeys == nil {
			s.auditKeys = map[string]bool{"abuseipdb": true}
		}
		for _, k := range auditKeyNames {
			if v, ok := b[k].(string); ok && v != "" {
				s.auditKeys[k] = true
			}
		}
		if clear, ok := b["clear"].([]any); ok {
			for _, k := range clear {
				if name, ok := k.(string); ok {
					delete(s.auditKeys, name)
				}
			}
		}
		return s.auditKeysView(), false
	}))
}

var auditKeyNames = []string{"ipinfo", "ip2location", "proxycheck", "abuseipdb", "scamalyticsUser", "scamalytics", "cloudflare", "ipqualityscore", "ipdata"}

func (s *server) auditKeysView() obj {
	if s.auditKeys == nil {
		s.auditKeys = map[string]bool{"abuseipdb": true} // one set, so the shot shows both states
	}
	out := obj{}
	for _, k := range auditKeyNames {
		out[k] = s.auditKeys[k]
	}
	return out
}

func auditRun(nodes []string) obj {
	rows := []obj{}
	for _, node := range nodes {
		rows = append(rows, obj{"node": node, "state": "done", "type": "datacenter", "grade": "C"})
	}
	return obj{"id": "run-1", "state": "done", "total": len(rows), "done": len(rows), "nodes": rows}
}

func auditReport(node string) obj {
	at := time.Now().UTC().Format(time.RFC3339)
	finding := func(axis, source, signal, note, url string, penalty int) obj {
		return obj{"axis": axis, "source": source, "signal": signal, "note": note, "url": url, "penalty": penalty, "at": at}
	}
	return obj{
		"ip": "198.51.100.45", "asn": 16509, "org": "Amazon.com, Inc.", "country": "US", "checkedAt": at,
		"type": obj{"type": "datacenter", "origin": "unknown", "confidence": "high",
			"reasons": []obj{{"text": "ASN 分类为托管 / 机房"}}},
		"quality": obj{"grade": "C", "score": 75, "reasons": []obj{
			{"text": "-15 Reddit 游客: 被网络安全策略拦截"}, {"text": "-10 Instagram 主页: 强制跳转登录页"}}},
		"ai": obj{"claude": obj{"access": "yes", "region": "US"}, "openai": obj{"access": "no", "region": "US"},
			"gemini": obj{"access": "yes", "region": "USA"}},
		"findings": []obj{
			finding("live", "google", "good", "Google 搜索: 正常返回搜索页", "https://www.google.com/search?q=weather&hl=en", 0),
			finding("live", "reddit", "bad", "Reddit 游客: 被网络安全策略拦截", "https://www.reddit.com/r/popular/", 15),
			finding("live", "instagram", "bad", "Instagram 主页: 强制跳转登录页", "https://www.instagram.com/instagram/", 10),
			finding("reputation", "proxycheck", "good", "proxycheck 未认定为代理", "https://proxycheck.io/v2/198.51.100.45?vpn=1&asn=1", 0),
			finding("reputation", "greynoise", "good", "GreyNoise 未观测到它扫描互联网", "https://viz.greynoise.io/ip/198.51.100.45", 0),
			finding("reputation", "dnsbl", "info", "Spamhaus ZEN 拒绝公共解析器查询, 结果未知", "https://check.spamhaus.org/listed/?searchterm=198.51.100.45", 0),
			finding("type", "ip-api", "info", "IP 分类: hosting true", "https://ip-api.com/#198.51.100.45", 0),
			finding("type", "layer3", "info", "ASN 分类: network.type hosting", "https://api.layer3intel.com/open/198.51.100.45", 0),
			finding("ai", "openai", "bad", "ChatGPT iOS 入口拒绝 (常见于 VPN / 机房段)", "https://ios.chat.openai.com/", 0),
		},
		"skipped": []obj{{"source": "abuseipdb", "reason": "no_key"}, {"source": "ipapi.is", "reason": "failed"}},
		"tags":    []string{"claude", "datacenter", "gemini", "grade-c"},
	}
}

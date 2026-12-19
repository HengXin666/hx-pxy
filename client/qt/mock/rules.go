package main

import (
	"fmt"
	"net/http"
	"time"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

// Rules shaped like a real Verge profile: a few hand-written rules, a long bilibili DIRECT block, RULE-SETs from
// providers, IP blocks, GEOIP and MATCH. /rules/groups folds them with hx-pxyd's own GroupRules, so the
// mock and the daemon fold the same way.

var biliDomains = []string{"bilibili.com", "bilibili.tv", "biliapi.net", "biliapi.com", "bilivideo.com", "bilivideo.cn",
	"hdslb.com", "acgvideo.com", "bilicomic.com", "biligame.com", "biligame.net", "im9.com", "bilibili.cn", "b23.tv"}

func (s *server) seedRules() {
	add := func(t, p, proxy, src string) {
		s.rules = append(s.rules, obj{"type": t, "payload": p, "proxy": proxy, "source": src})
	}
	add("ProcessName", "hx-pxyd", "DIRECT", "client")
	add("DomainSuffix", "anthropic.com", "CLAUDE", "global:merge")
	add("DomainSuffix", "claude.ai", "CLAUDE", "global:merge")
	add("DomainSuffix", "bilibili.com", "DIRECT", "enhancement:rules")
	add("RuleSet", "openai", "CLAUDE", "profile")
	add("DomainSuffix", "netflix.com", "🎥 Netflix", "profile")
	add("DomainSuffix", "nflxvideo.net", "🎥 Netflix", "profile")
	add("DomainSuffix", "youtube.com", "📹 YouTube", "profile")
	add("DomainKeyword", "telegram", "良心云", "profile")
	add("GeoSite", "github", "良心云", "profile")
	for i := 0; i < 312; i++ {
		d := biliDomains[i%len(biliDomains)]
		if i >= len(biliDomains) {
			d = fmt.Sprintf("upos-sz-mirror%02d.%s", i, d)
		}
		add("DomainSuffix", d, "DIRECT", "profile")
	}
	add("RuleSet", "applications", "DIRECT", "profile")
	add("RuleSet", "private", "DIRECT", "profile")
	add("RuleSet", "reject", "REJECT", "profile")
	add("RuleSet", "proxy", "良心云", "profile")
	for i, h := range hosts {
		add([]string{"DomainSuffix", "Domain", "DomainKeyword"}[i%3], h, []string{"良心云", "自动选择", "DIRECT", "WorkBuddy"}[i%4], "profile")
	}
	for i := 0; i < 120; i++ {
		add("IPCIDR", fmt.Sprintf("%d.%d.0.0/16", 1+i%223, i%255), "DIRECT", "profile")
	}
	add("RuleSet", "cncidr", "DIRECT", "profile")
	add("GeoIP", "CN", "DIRECT", "profile")
	add("Match", "", "漏网之鱼", "profile")
	updated := time.Now().Add(-5 * time.Hour).UTC().Format(time.RFC3339)
	for _, p := range []struct {
		name, behavior string
		count          int
	}{{"applications", "Classical", 42}, {"cncidr", "IPCIDR", 8735}, {"openai", "Domain", 66}, {"private", "Domain", 117},
		{"proxy", "Domain", 15240}, {"reject", "Domain", 63215}} {
		s.providers = append(s.providers, obj{"name": p.name, "behavior": p.behavior, "format": "YamlRule",
			"vehicleType": "HTTP", "ruleCount": p.count, "updatedAt": updated})
	}
}

func (s *server) typedRules() []clientprofile.Rule {
	out := make([]clientprofile.Rule, 0, len(s.rules))
	for _, r := range s.rules {
		out = append(out, clientprofile.Rule{Type: r["type"].(string), Payload: r["payload"].(string), Proxy: r["proxy"].(string), Source: r["source"].(string)})
	}
	return out
}

func (s *server) typedProviders() []clientprofile.RuleProvider {
	out := make([]clientprofile.RuleProvider, 0, len(s.providers))
	for _, p := range s.providers {
		out = append(out, clientprofile.RuleProvider{Name: p["name"].(string), Behavior: p["behavior"].(string), Format: p["format"].(string),
			VehicleType: p["vehicleType"].(string), RuleCount: p["ruleCount"].(int), UpdatedAt: p["updatedAt"].(string)})
	}
	return out
}

func (s *server) ruleRoutes(m *http.ServeMux) {
	m.HandleFunc("GET "+prefix+"/rules/groups", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		grouped, err := clientprofile.GroupRules(s.typedRules(), s.typedProviders(), clientprofile.RuleGroupBy(r.URL.Query().Get("by")), r.URL.Query().Get("q"))
		s.mu.Unlock()
		if err != nil {
			writeErr(w, 400, "invalid_request", err.Error())
			return
		}
		writeJSON(w, grouped)
	})
	m.HandleFunc("GET "+prefix+"/rule-providers", s.read(func(*http.Request) any { return s.providers }))
	m.HandleFunc("POST "+prefix+"/rule-providers/{name}/refresh", func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(600 * time.Millisecond)
		s.mu.Lock()
		defer s.mu.Unlock()
		for _, p := range s.providers {
			if p["name"] == r.PathValue("name") {
				p["updatedAt"] = time.Now().UTC().Format(time.RFC3339)
				writeJSON(w, p)
				return
			}
		}
		writeErr(w, 404, "not_found", "没有这个 rule provider")
	})
}

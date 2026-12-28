package mihomo

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

func compileFresh(t *testing.T, document clientprofile.Document) (map[string]any, Compiled) {
	t.Helper()
	compiler, err := NewCompiler(clientTestRepository(t), plaintextCipher{})
	if err != nil {
		t.Fatal(err)
	}
	compiler.SetClientSource(staticClientSource{document: document})
	compiled, err := compiler.Compile(context.Background())
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	return decodeDocument(t, compiled.YAML), compiled
}

func TestFreshRulesGoLastBeforeMatch(t *testing.T) {
	document := clientTestDocument()
	document.Config["rules"] = []any{"DOMAIN-SUFFIX,ads.example,REJECT", "DOMAIN-KEYWORD,track,REJECT-DROP,no-resolve",
		"DOMAIN-SUFFIX,example.com,节点选择", "MATCH,节点选择"}
	document.RuleSources = []string{"profile", "profile", "enhancement:rules", "profile"}
	got, compiled := compileFresh(t, document)
	rules := strings.Join(toStringList(got["rules"]), "|")
	want := strings.Join([]string{clientProcessRule, clientTunnelRules[0], clientTunnelRules[1], "DOMAIN-SUFFIX,ads.example,REJECT", "DOMAIN-KEYWORD,track,REJECT-DROP,no-resolve",
		"DOMAIN-SUFFIX,example.com,节点选择", "RULE-SET,hx-private,DIRECT", "RULE-SET,hx-cn,DIRECT",
		"RULE-SET,hx-cn-ip,DIRECT,no-resolve", "MATCH,节点选择"}, "|")
	if rules != want {
		t.Fatalf("rules = %v\nwant    %v", rules, want)
	}
	if sources := strings.Join(compiled.ClientRuleSources, "|"); sources != "client|client|client|profile|profile|enhancement:rules|client|client|client|profile" {
		t.Fatalf("rule sources = %v", sources)
	}
	providers := got["rule-providers"].(map[string]any)
	cn := providers["hx-cn"].(map[string]any)
	if cn["proxy"] != clientprofile.FetchGroup || cn["format"] != "mrs" || cn["behavior"] != "domain" || cn["interval"] != 86400 {
		t.Fatalf("hx-cn = %v", cn)
	}
	var fastest map[string]any
	for _, entry := range listOf(got["proxy-groups"]) {
		if entryName(entry) == clientprofile.FetchGroup {
			fastest = entry.(map[string]any)
		}
	}
	if fastest == nil || fastest["type"] != "url-test" || fastest["hidden"] != true ||
		fastest["include-all"] != nil || fastest["include-all-providers"] != true ||
		strings.Join(toStringList(fastest["proxies"]), "|") != "香港01" {
		t.Fatalf("fetch group = %v", fastest)
	}
	if got["geo-auto-update"] != true || got["geox-url"] == nil {
		t.Fatalf("geo refresh: auto=%v urls=%v", got["geo-auto-update"], got["geox-url"])
	}
	for _, entry := range listOf(got["listeners"]) {
		if entryName(entry) == clientprofile.FetchGroup {
			t.Fatal("fetch listener present before a port was allocated")
		}
	}
}

func TestFreshRulesKeepProfileGeoAndAddListener(t *testing.T) {
	document := clientTestDocument()
	document.Config["geo-auto-update"] = false
	document.Config["geox-url"] = map[string]any{"geoip": "https://example.test/geoip.dat"}
	document.Ports.Fetch = 17999
	got, compiled := compileFresh(t, document)
	if got["geo-auto-update"] != false || got["geox-url"].(map[string]any)["geoip"] != "https://example.test/geoip.dat" {
		t.Fatalf("profile geo settings overridden: %v %v", got["geo-auto-update"], got["geox-url"])
	}
	var listener map[string]any
	for _, entry := range listOf(got["listeners"]) {
		if entryName(entry) == clientprofile.FetchGroup {
			listener = entry.(map[string]any)
		}
	}
	if listener == nil || listener["port"] != 17999 || listener["proxy"] != clientprofile.FetchGroup || listener["listen"] != "127.0.0.1" {
		t.Fatalf("fetch listener = %v", listener)
	}
	found := false
	for _, endpoint := range compiled.Endpoints {
		found = found || endpoint.ID == "client-fetch" && endpoint.Port == 17999
	}
	if !found {
		t.Fatalf("endpoints = %v, want client-fetch", compiled.Endpoints)
	}
}

func TestFreshRulesWithoutProxiesGoDirect(t *testing.T) {
	document := clientTestDocument()
	delete(document.Config, "proxies")
	document.Config["proxy-groups"] = []any{map[string]any{"name": "节点选择", "type": "select", "proxies": []any{"DIRECT"}}}
	document.Ports.Fetch = 17998
	got, _ := compileFresh(t, document)
	for _, entry := range listOf(got["proxy-groups"]) {
		if entryName(entry) == clientprofile.FetchGroup {
			t.Fatal("url-test group without proxies")
		}
	}
	if proxy := got["rule-providers"].(map[string]any)["hx-cn"].(map[string]any)["proxy"]; proxy != "DIRECT" {
		t.Fatalf("hx-cn proxy = %v, want DIRECT", proxy)
	}
}

func TestFreshRulesNameConflict(t *testing.T) {
	document := clientTestDocument()
	document.Config["rule-providers"] = map[string]any{"hx-cn": map[string]any{"type": "http"}}
	compiler, err := NewCompiler(clientTestRepository(t), plaintextCipher{})
	if err != nil {
		t.Fatal(err)
	}
	compiler.SetClientSource(staticClientSource{document: document})
	var compileErr *clientprofile.CompileError
	if _, err := compiler.Compile(context.Background()); !errors.As(err, &compileErr) || compileErr.Code != "name_conflict" {
		t.Fatalf("Compile() error = %v, want name_conflict", err)
	}
}

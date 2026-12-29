package mihomo

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
	"github.com/HengXin666/hx-pxy/internal/store"
	"github.com/HengXin666/hx-pxy/internal/systemsettings"
)

// clientRepository is chainRepository with stored global settings, so the
// server TUN and its IN-TYPE rule are present to be dropped.
type clientRepository struct {
	chainRepository
	settings string
}

func (r clientRepository) GetMetadata(_ context.Context, key string) (string, error) {
	if key == systemsettings.MetadataKey && r.settings != "" {
		return r.settings, nil
	}
	return "", store.ErrNotFound
}

type staticClientSource struct{ document clientprofile.Document }

func (s staticClientSource) ClientDocument(context.Context) (clientprofile.Document, error) {
	return s.document, nil
}

func clientTestRepository(t *testing.T) clientRepository {
	node := chainNodeRecord(t, "n1", "aaaaaaaaaaaaaaaaaaaa")
	return clientRepository{
		chainRepository: chainRepository{
			groups: []store.ProxyGroupRecord{{
				ID: "g1", Name: "hx-exit", Enabled: true, Strategy: "manual",
				SourceSpecJSON: `{"node_ids":["n1"]}`,
			}},
			nodes:      []store.NodeConfigRecord{node},
			candidates: []store.GroupNodeCandidate{{NodeConfigRecord: node}},
		},
		settings: `{"tun":{"enabled":true,"proxy_group_id":"g1"},"dns":{"enabled":true}}`,
	}
}

func clientTestDocument() clientprofile.Document {
	return clientprofile.Document{
		Config: map[string]any{
			"external-controller": "0.0.0.0:9090",
			"secret":              "leak",
			"mixed-port":          7890,
			"sniffer":             map[string]any{"enable": true},
			"dns":                 map[string]any{"enable": false, "enhanced-mode": "fake-ip"},
			"proxies":             []any{map[string]any{"name": "香港01", "type": "socks5", "server": "127.0.0.9", "port": 1080}},
			"proxy-groups":        []any{map[string]any{"name": "节点选择", "type": "select", "proxies": []any{"香港01"}}},
			"rules":               []any{"DOMAIN-SUFFIX,example.com,节点选择", "MATCH,节点选择"},
		},
		RuleSources: []string{"enhancement:rules", "profile"},
		Mode:        clientprofile.ModeGlobal,
		TUN:         true,
		Ports:       clientprofile.Ports{Mixed: 7897, Socks: 7898},
	}
}

func TestCompileMergesClientDocument(t *testing.T) {
	compiler, err := NewCompiler(clientTestRepository(t), plaintextCipher{})
	if err != nil {
		t.Fatal(err)
	}
	compiler.SetClientSource(staticClientSource{document: clientTestDocument()})
	compiled, err := compiler.Compile(context.Background())
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	document := decodeDocument(t, compiled.YAML)
	if document["mode"] != "global" || document["mixed-port"] != 7897 || document["socks-port"] != 7898 || document["allow-lan"] != false {
		t.Fatalf("client overrides: mode=%v mixed=%v socks=%v lan=%v", document["mode"], document["mixed-port"], document["socks-port"], document["allow-lan"])
	}
	for _, key := range []string{"external-controller", "secret"} {
		if _, present := document[key]; present {
			t.Fatalf("profile %s reached the document", key)
		}
	}
	if document["sniffer"] == nil {
		t.Fatal("a profile key the control plane does not own was dropped")
	}
	tun := document["tun"].(map[string]any)
	if tun["enable"] != true || tun["device"] != managedTUNDevice || tun["stack"] != "system" || compiled.TUNDevice != managedTUNDevice {
		t.Fatalf("tun = %v device=%q", tun, compiled.TUNDevice)
	}
	if !slices.Contains(toStringList(tun["exclude-interface"]), "virbr0") {
		t.Fatalf("tun exclude-interface = %v, want libvirt bridges kept off the TUN", tun["exclude-interface"])
	}
	if uids := fmt.Sprint(tun["exclude-uid"]); uids != "[65534]" {
		t.Fatalf("tun exclude-uid = %v, want libvirt dnsmasq (nobody) resolving without fake-ip", tun["exclude-uid"])
	}
	if dns := document["dns"].(map[string]any); dns["enable"] != true || dns["enhanced-mode"] != "fake-ip" {
		t.Fatalf("dns = %v, want the profile dns with TUN forcing enable", dns)
	}
	rules := toStringList(document["rules"])
	want := []string{clientProcessRule, "PROCESS-NAME,hxoad,DIRECT", "DOMAIN-SUFFIX,example.com,节点选择", "RULE-SET,hx-private,DIRECT", "RULE-SET,hx-cn,DIRECT",
		"RULE-SET,hx-cn-ip,DIRECT,no-resolve", "MATCH,节点选择"}
	if strings.Join(rules, "|") != strings.Join(want, "|") {
		t.Fatalf("rules = %v, want %v (the server TUN rule and MATCH,DIRECT dropped)", rules, want)
	}
	if strings.Join(compiled.ClientRuleSources, "|") != "client|client|enhancement:rules|client|client|client|profile" {
		t.Fatalf("rule sources = %v", compiled.ClientRuleSources)
	}
	if strings.Join(compiled.ClientGroups, "|") != "节点选择" {
		t.Fatalf("client groups = %v", compiled.ClientGroups)
	}
	if chainProxyByName(t, document, "香港01") == nil || chainProxyByName(t, document, nodeProxyName("aaaaaaaaaaaaaaaaaaaa")) == nil {
		t.Fatal("hx-pxy and profile proxies must both be present")
	}
	if compiled.ProxyCount != 2 {
		t.Fatalf("proxy count = %d", compiled.ProxyCount)
	}
	ports := map[string]int{}
	for _, endpoint := range compiled.Endpoints {
		ports[endpoint.ID] = endpoint.Port
	}
	if ports["client-mixed"] != 7897 || ports["client-socks"] != 7898 {
		t.Fatalf("endpoints = %+v", compiled.Endpoints)
	}
	again, err := compiler.Compile(context.Background())
	if err != nil || string(again.YAML) != string(compiled.YAML) {
		t.Fatal("client compile is not stable")
	}
}

func TestCompileWithoutClientSourceKeepsServerDocument(t *testing.T) {
	compiler, err := NewCompiler(clientTestRepository(t), plaintextCipher{})
	if err != nil {
		t.Fatal(err)
	}
	compiled, err := compiler.Compile(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	rules := toStringList(decodeDocument(t, compiled.YAML)["rules"])
	if strings.Join(rules, "|") != "IN-TYPE,TUN,hx-exit|MATCH,DIRECT" || compiled.ClientGroups != nil {
		t.Fatalf("server rules = %v", rules)
	}
}

func TestCompileClientNameConflict(t *testing.T) {
	for name, document := range map[string]clientprofile.Document{
		"group": {Config: map[string]any{"proxy-groups": []any{map[string]any{"name": "hx-exit", "type": "select", "proxies": []any{"DIRECT"}}}}},
		"proxy": {Config: map[string]any{"proxies": []any{map[string]any{"name": "DIRECT", "type": "direct"}}}},
	} {
		compiler, err := NewCompiler(clientTestRepository(t), plaintextCipher{})
		if err != nil {
			t.Fatal(err)
		}
		_, err = compiler.compileWith(context.Background(), EntryHub{}, &document)
		var compileErr *clientprofile.CompileError
		if !errors.As(err, &compileErr) || compileErr.Code != "name_conflict" {
			t.Errorf("%s: err = %v, want name_conflict", name, err)
		}
	}
}

func TestMergeClientRulesKeepsOnlyInboundScopedRules(t *testing.T) {
	hx := []string{
		"SUB-RULE,(IN-NAME,hxe-hub),hxe-hub",
		"AND,((IN-NAME,hx-in-a),(IN-USER,u)),exit",
		"DOMAIN-SUFFIX,server-site.example,exit",
		"IN-NAME,hx-in-b,exit",
		"IN-TYPE,TUN,exit",
		"NETWORK,tcp,REJECT",
		"MATCH,DIRECT",
	}
	rules, sources := mergeClientRules(hx, []any{"GEOIP,CN,DIRECT"}, nil)
	want := []string{
		clientProcessRule, "PROCESS-NAME,hxoad,DIRECT", "SUB-RULE,(IN-NAME,hxe-hub),hxe-hub", "AND,((IN-NAME,hx-in-a),(IN-USER,u)),exit",
		"IN-NAME,hx-in-b,exit", "GEOIP,CN,DIRECT", "MATCH,DIRECT",
	}
	if strings.Join(rules, "|") != strings.Join(want, "|") || len(sources) != len(rules) {
		t.Fatalf("rules = %v sources = %v", rules, sources)
	}
	if sources[5] != clientprofile.SourceProfile || sources[6] != clientprofile.SourceClient {
		t.Fatalf("sources = %v", sources)
	}
}

func TestClientPortCollidesWithControlPlaneEndpoint(t *testing.T) {
	document := map[string]any{}
	_, err := applyClientOverrides(document, clientprofile.Document{Ports: clientprofile.Ports{Mixed: 7890}},
		[]Endpoint{{Name: "shared mixed", Port: 7890}})
	if err == nil || !strings.Contains(err.Error(), "shared mixed") {
		t.Fatalf("err = %v, want the colliding endpoint named", err)
	}
}

func TestCapabilityPermitted(t *testing.T) {
	raw := make([]byte, 20)
	binary.LittleEndian.PutUint32(raw[0:4], 0x02000002)
	binary.LittleEndian.PutUint32(raw[4:8], 1<<capNetAdmin)
	if !capabilityPermitted(raw, capNetAdmin) {
		t.Fatal("cap_net_admin not read from the permitted set")
	}
	binary.LittleEndian.PutUint32(raw[4:8], 1<<13)
	if capabilityPermitted(raw, capNetAdmin) || capabilityPermitted(raw[:8], capNetAdmin) {
		t.Fatal("capability reported without the bit")
	}
}

func toStringList(value any) []string {
	out := make([]string, 0)
	if list, ok := value.([]any); ok {
		for _, item := range list {
			out = append(out, item.(string))
		}
	}
	return out
}

// The proxy connector of the Cloudflare tunnel reaches the edge the way the
// profile says (its CF-Tunnel group under Clash Verge), whichever socket
// carries it: no process rule sends cloudflared DIRECT ahead of the profile.
// hxoad still goes DIRECT before any profile rule.
func TestClientRulesLeaveTheTunnelEdgeToTheProfile(t *testing.T) {
	document := clientTestDocument()
	document.Config["proxy-groups"] = []any{
		map[string]any{"name": "节点选择", "type": "select", "proxies": []any{"香港01"}},
		map[string]any{"name": "CF-Tunnel", "type": "select", "proxies": []any{"香港01"}},
	}
	document.Config["rules"] = []any{
		"DOMAIN-SUFFIX,argotunnel.com,CF-Tunnel", "IP-CIDR,198.41.192.0/24,CF-Tunnel,no-resolve",
		"IP-CIDR6,2606:4700:a0::/44,CF-Tunnel,no-resolve", "MATCH,节点选择",
	}
	document.RuleSources = nil
	got, compiled := compileFresh(t, document)
	rules := toStringList(got["rules"])
	hxoad := slices.Index(rules, "PROCESS-NAME,hxoad,DIRECT")
	edge := slices.Index(rules, "IP-CIDR,198.41.192.0/24,CF-Tunnel,no-resolve")
	if hxoad < 0 || edge < 0 || hxoad > slices.Index(rules, "DOMAIN-SUFFIX,argotunnel.com,CF-Tunnel") {
		t.Fatalf("rules = %v, want hxoad DIRECT ahead of the profile's tunnel rules", rules)
	}
	for _, rule := range rules[:edge] {
		if strings.Contains(strings.ToLower(rule), "cloudflared") {
			t.Fatalf("rule %q catches the tunnel connector before the profile's CF-Tunnel rules: %v", rule, rules)
		}
	}
	validateWithMihomo(t, compiled.YAML)
}

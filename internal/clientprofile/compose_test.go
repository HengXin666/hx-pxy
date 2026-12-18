package clientprofile

import (
	"context"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

var updateGolden = flag.Bool("update", false, "rewrite golden files")

func readFixture(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "compose", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func fixtureInput(t *testing.T) ComposeInput {
	return ComposeInput{
		ProfileName: "良心云",
		Content:     []byte(readFixture(t, "profile.yaml")),
		ProfileLayers: map[Kind]string{
			KindMerge: readFixture(t, "merge.yaml"), KindRules: readFixture(t, "rules.yaml"),
			KindProxies: readFixture(t, "proxies.yaml"), KindGroups: readFixture(t, "groups.yaml"),
			KindScript: readFixture(t, "script.js"),
		},
		GlobalLayers: map[Kind]string{
			KindMerge: readFixture(t, "global-merge.yaml"), KindScript: readFixture(t, "global-script.js"),
		},
		ClientSettings: Settings{Mode: ModeGlobal, TUN: true, Ports: Ports{Mixed: 7897}},
	}
}

// TestComposeGolden pins the whole layer pipeline: profile → merge → rules →
// proxies → groups → script → global merge → global script.
func TestComposeGolden(t *testing.T) {
	document, err := Compose(context.Background(), fixtureInput(t))
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := yaml.Marshal(document.Config)
	if err != nil {
		t.Fatal(err)
	}
	golden := filepath.Join("testdata", "compose", "golden.yaml")
	if *updateGolden {
		if err := os.WriteFile(golden, encoded, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != string(encoded) {
		t.Fatalf("composed document differs from %s (run with -update after checking):\n%s", golden, encoded)
	}
	// Same input, same bytes: the compiler relies on a stable document.
	again, err := Compose(context.Background(), fixtureInput(t))
	if err != nil {
		t.Fatal(err)
	}
	if encodedAgain, _ := yaml.Marshal(again.Config); string(encodedAgain) != string(encoded) {
		t.Fatal("compose is not deterministic")
	}
	if document.Mode != ModeGlobal || !document.TUN || document.Ports.Mixed != 7897 {
		t.Fatalf("client overrides not carried: %+v", document)
	}
}

func TestComposeRuleOrderAndSources(t *testing.T) {
	document, err := Compose(context.Background(), fixtureInput(t))
	if err != nil {
		t.Fatal(err)
	}
	rules := asList(document.Config["rules"])
	want := []struct{ rule, source string }{
		{"DOMAIN,script.3.example,DIRECT", "enhancement:script"},
		{"DOMAIN-SUFFIX,bilibili.com,DIRECT", "enhancement:rules"},
		{"DOMAIN,merge-first.example,DIRECT", "enhancement:merge"},
		{"DOMAIN-SUFFIX,ads.example,广告", "profile"},
		{"GEOIP,CN,DIRECT", "profile"},
		{"DOMAIN-SUFFIX,append-before-match.example,DIRECT", "enhancement:rules"},
		{"DOMAIN,global-merge.example,DIRECT", "global:merge"},
		{"MATCH,节点选择", "profile"},
	}
	if len(rules) != len(want) || len(document.RuleSources) != len(want) {
		t.Fatalf("rules = %v sources = %v", rules, document.RuleSources)
	}
	for index, expected := range want {
		if rules[index] != expected.rule || document.RuleSources[index] != expected.source {
			t.Errorf("rule %d = %v (%s), want %s (%s)", index, rules[index], document.RuleSources[index], expected.rule, expected.source)
		}
	}
}

func TestComposeDeleteSemantics(t *testing.T) {
	document, err := Compose(context.Background(), fixtureInput(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, proxy := range asList(document.Config["proxies"]) {
		if itemName(proxy) == "过期节点" {
			t.Fatal("deleted proxy is still present")
		}
	}
	for _, group := range asList(document.Config["proxy-groups"]) {
		if itemName(group) == "广告" {
			t.Fatal("deleted group is still present")
		}
		for _, member := range asList(group.(map[string]any)["proxies"]) {
			if member == "过期节点" {
				t.Fatal("deleted proxy is still a group member")
			}
		}
	}
	if first := itemName(asList(document.Config["proxies"])[0]); first != "自建" {
		t.Fatalf("prepended proxy is %q, want 自建 first", first)
	}
}

func TestMergeSpecialKeysAndDeepMerge(t *testing.T) {
	config := map[string]any{
		"dns":          map[string]any{"enable": true, "nameserver": []any{"a"}},
		"rules":        []any{"DOMAIN,a,DIRECT", "MATCH,DIRECT"},
		"proxies":      []any{map[string]any{"name": "p1"}},
		"proxy-groups": []any{map[string]any{"name": "g1"}},
	}
	ApplyMerge(config, map[string]any{
		"dns":                  map[string]any{"nameserver": []any{"b"}, "ipv6": false},
		"prepend-rules":        []any{"DOMAIN,first,DIRECT"},
		"append-rules":         []any{"DOMAIN,last,DIRECT"},
		"prepend-proxies":      []any{map[string]any{"name": "p0"}},
		"append-proxies":       []any{map[string]any{"name": "p2"}},
		"prepend-proxy-groups": []any{map[string]any{"name": "g0"}},
		"append-proxy-groups":  []any{map[string]any{"name": "g2"}},
	})
	dns := config["dns"].(map[string]any)
	if dns["enable"] != true || dns["ipv6"] != false || asList(dns["nameserver"])[0] != "b" {
		t.Fatalf("deep merge: %v", dns)
	}
	if got := strings.Join(toStrings(config["rules"]), "|"); got != "DOMAIN,first,DIRECT|DOMAIN,a,DIRECT|DOMAIN,last,DIRECT|MATCH,DIRECT" {
		t.Fatalf("rules = %s", got)
	}
	if got := names(config["proxies"]); got != "p0|p1|p2" {
		t.Fatalf("proxies = %s", got)
	}
	if got := names(config["proxy-groups"]); got != "g0|g1|g2" {
		t.Fatalf("groups = %s", got)
	}
	for _, key := range []string{"prepend-rules", "append-proxies"} {
		if _, leaked := config[key]; leaked {
			t.Fatalf("special key %s leaked into the document", key)
		}
	}
}

func TestScriptTimeout(t *testing.T) {
	started := time.Now()
	_, err := RunScript(context.Background(), "function main(c){ while(true){} }", map[string]any{}, "p")
	if err == nil || !strings.Contains(err.Error(), "exceeded") {
		t.Fatalf("err = %v, want timeout", err)
	}
	if elapsed := time.Since(started); elapsed > ScriptTimeout+2*time.Second {
		t.Fatalf("timeout took %s", elapsed)
	}
}

func TestScriptErrors(t *testing.T) {
	cases := map[string]string{
		"no main":      "var x = 1;",
		"throws":       "function main(c){ throw new Error('boom') }",
		"returns null": "function main(c){ return null }",
		"syntax":       "function main(c{",
	}
	for name, source := range cases {
		if _, err := RunScript(context.Background(), source, map[string]any{}, "p"); err == nil {
			t.Errorf("%s: want error", name)
		}
	}
}

func TestComposeRejectsBrokenProfile(t *testing.T) {
	_, err := Compose(context.Background(), ComposeInput{Content: []byte("- not\n- a mapping\n")})
	var compileErr *CompileError
	if err == nil || !errors.As(err, &compileErr) || compileErr.Code != "compile_failed" {
		t.Fatalf("err = %v, want compile_failed", err)
	}
}

func toStrings(value any) []string {
	out := make([]string, 0)
	for _, item := range asList(value) {
		out = append(out, ruleText(item))
	}
	return out
}

func names(value any) string {
	out := make([]string, 0)
	for _, item := range asList(value) {
		out = append(out, itemName(item))
	}
	return strings.Join(out, "|")
}

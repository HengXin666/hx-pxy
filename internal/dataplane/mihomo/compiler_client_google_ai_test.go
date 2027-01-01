package mihomo

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
	"github.com/HengXin666/hx-pxy/internal/ipaudit"
)

// googleAIDocument is a profile whose catch-all Google rule points at the
// user's group, with the Gemini class group holding one verified exit.
func googleAIDocument(classMembers ...any) clientprofile.Document {
	document := clientTestDocument()
	document.RouteGoogleAI = true
	document.Config["proxies"] = []any{
		map[string]any{"name": "香港01", "type": "socks5", "server": "127.0.0.9", "port": 1080},
		map[string]any{"name": "日本01", "type": "socks5", "server": "127.0.0.10", "port": 1080},
	}
	document.Config["proxy-groups"] = []any{
		map[string]any{"name": "节点选择", "type": "select", "proxies": []any{"香港01", "日本01"}},
		map[string]any{"name": ipaudit.GeminiGroup, "type": "select", "proxies": classMembers},
	}
	document.Config["rules"] = []any{"DOMAIN-KEYWORD,google,节点选择", "MATCH,节点选择"}
	document.RuleSources = []string{"profile", "profile"}
	return document
}

func groupNamed(t *testing.T, document map[string]any, name string) map[string]any {
	t.Helper()
	for _, entry := range listOf(document["proxy-groups"]) {
		if entryName(entry) == name {
			return entry.(map[string]any)
		}
	}
	return nil
}

// Code Assist hosts match the profile's DOMAIN-KEYWORD,google first; the
// route has to sit before it and lead to the class's exits with a health check.
func TestGoogleAIRouteGoesBeforeTheProfileRules(t *testing.T) {
	got, compiled := compileFresh(t, googleAIDocument("日本01"))
	rules := toStringList(got["rules"])
	want := []string{clientProcessRule, clientTunnelRule, googleAIRule}
	if !slices.Equal(rules[:len(want)], want) || slices.Index(rules, googleAIRule) > slices.Index(rules, "DOMAIN-KEYWORD,google,节点选择") {
		t.Fatalf("rules = %v\nwant prefix %v", rules, want)
	}
	if source := compiled.ClientRuleSources[2]; source != clientprofile.SourceClient {
		t.Fatalf("google ai rule source = %q", source)
	}
	group := groupNamed(t, got, googleAIName)
	if group == nil || group["type"] != "url-test" || group["hidden"] != true || group["url"] != googleAIHealthURL ||
		!slices.Equal(toStringList(group["proxies"]), []string{"日本01"}) {
		t.Fatalf("hx-google-ai group = %v", group)
	}
	provider := got["rule-providers"].(map[string]any)[googleAIName].(map[string]any)
	payload := toStringList(provider["payload"])
	if provider["type"] != "inline" || provider["behavior"] != "classical" ||
		!slices.Contains(payload, "DOMAIN-KEYWORD,cloudcode-pa.googleapis.com") ||
		!slices.Contains(payload, "DOMAIN-SUFFIX,accounts.google.com") || !slices.Contains(payload, "DOMAIN-SUFFIX,oauth2.googleapis.com") {
		t.Fatalf("hx-google-ai provider = %v", provider)
	}
}

// No verified exit yet (the class holds only REJECT): the profile decides,
// so Google AI never lands on REJECT.
func TestGoogleAIRouteWaitsForAVerifiedExit(t *testing.T) {
	got, _ := compileFresh(t, googleAIDocument("REJECT"))
	if slices.Contains(toStringList(got["rules"]), googleAIRule) || groupNamed(t, got, googleAIName) != nil {
		t.Fatalf("rules = %v, want no route while the class is empty", got["rules"])
	}
}

func TestGoogleAIRouteOffKeepsTheDocument(t *testing.T) {
	document := googleAIDocument("日本01")
	document.RouteGoogleAI = false
	got, _ := compileFresh(t, document)
	if slices.Contains(toStringList(got["rules"]), googleAIRule) || groupNamed(t, got, googleAIName) != nil {
		t.Fatalf("rules = %v, want no route when off", got["rules"])
	}
	if _, ok := asMap(got["rule-providers"])[googleAIName]; ok {
		t.Fatal("hx-google-ai provider present with the route off")
	}
}

// Members a provider holds reach the group by the class group's filter.
func TestGoogleAIRouteFollowsTheClassFilter(t *testing.T) {
	class := map[string]any{"name": ipaudit.GeminiGroup, "type": "select", "include-all-providers": true, "filter": "^(?:日本01)$"}
	group, ok := googleAIGroup(class)
	if !ok || group["include-all-providers"] != true || group["filter"] != "^(?:日本01)$" {
		t.Fatalf("group = %v, %v", group, ok)
	}
}

func TestGoogleAIGroupNameIsOwned(t *testing.T) {
	document := googleAIDocument("日本01")
	groups := document.Config["proxy-groups"].([]any)
	document.Config["proxy-groups"] = append(groups, map[string]any{"name": googleAIName, "type": "select", "proxies": []any{"香港01"}})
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

// Mihomo accepts the compiled route (`mihomo -t`), when it is on PATH.
func TestGoogleAIRouteValidatesWithMihomo(t *testing.T) {
	binary, err := exec.LookPath("mihomo")
	if err != nil {
		t.Skip("mihomo is not available")
	}
	compiled, _ := compileCoexist(t, googleAIDocument("日本01"), nil, true)
	directory := t.TempDir()
	path := filepath.Join(directory, "config.yaml")
	if err := os.WriteFile(path, compiled.YAML, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if output, err := exec.CommandContext(ctx, binary, "-t", "-d", directory, "-f", path).CombinedOutput(); err != nil {
		t.Fatalf("mihomo -t = %v\n%s", err, output)
	}
}

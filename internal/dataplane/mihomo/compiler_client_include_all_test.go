package mihomo

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
	"github.com/HengXin666/hx-pxy/internal/store"
)

// A profile group with include-all sees the profile's proxies only, never
// hx-pxy's own (compiler_client_include_all.go).

func includeAllProfile() clientprofile.Document {
	proxy := func(name, kind string) map[string]any {
		return map[string]any{"name": name, "type": kind, "server": "127.0.0.9", "port": 1080}
	}
	return clientprofile.Document{
		Config: map[string]any{
			"proxies": []any{
				proxy("香港01", "socks5"), proxy("美国01", "http"), proxy("日本01", "socks5"),
				proxy("CF-Tunnel-01", "http"), map[string]any{"name": "直连", "type": "direct"},
			},
			"proxy-providers": map[string]any{
				"sub": map[string]any{"type": "file", "path": "./sub.yaml"},
			},
			"proxy-groups": []any{
				map[string]any{"name": "🔁 非港轮询", "type": "load-balance", "include-all": true,
					"exclude-filter": "港", "exclude-type": "Direct", "url": "https://www.gstatic.com/generate_204", "interval": 300},
				map[string]any{"name": "美日", "type": "select", "proxies": []any{"DIRECT"},
					"include-all-proxies": 1, "filter": "美`日"},
				map[string]any{"name": "重复", "type": "select", "include-all-proxies": true, "filter": "美`国01"},
				map[string]any{"name": "非港", "type": "select", "include-all": true, "filter": "^(?!.*港).*$"},
				map[string]any{"name": "CF", "type": "select", "include-all": true, "filter": "(?i)^cf-tunnel"},
				map[string]any{"name": "空", "type": "select", "include-all-proxies": true, "filter": "不存在"},
				map[string]any{"name": "空回退", "type": "select", "include-all-proxies": true, "filter": "不存在",
					"empty-fallback": "REJECT"},
				map[string]any{"name": "手选", "type": "select", "proxies": []any{"香港01", "🔁 非港轮询"}},
			},
			"rules": []any{"MATCH,手选"},
		},
		Mode:  clientprofile.ModeRule,
		Ports: clientprofile.Ports{Mixed: 7897},
	}
}

// wantIncludeAll is what Mihomo makes of the profile's groups on a document
// holding only the profile: AllProxies sorted by name (日本01 < 直连 < 美国01
// < 香港01 in UTF-8 byte order), each proxy once per filter part it matches.
// Checked against a running Mihomo v1.19.35 (/proxies `all`).
var wantIncludeAll = map[string]string{
	"🔁 非港轮询":                 "CF-Tunnel-01|日本01|直连|美国01|香港01",
	"美日":                     "DIRECT|日本01|美国01",
	"重复":                     "美国01|美国01",
	"非港":                     "CF-Tunnel-01|日本01|直连|美国01",
	"CF":                     "CF-Tunnel-01",
	"空":                      "COMPATIBLE",
	"空回退":                    "REJECT",
	"手选":                     "香港01|🔁 非港轮询",
	clientprofile.FetchGroup: "CF-Tunnel-01|日本01|直连|美国01|香港01",
}

func groupsByName(document map[string]any) map[string]map[string]any {
	groups := make(map[string]map[string]any)
	for _, entry := range listOf(document["proxy-groups"]) {
		groups[entryName(entry)] = entry.(map[string]any)
	}
	return groups
}

func assertIncludeAllLimited(t *testing.T, document map[string]any) {
	t.Helper()
	groups := groupsByName(document)
	for name, want := range wantIncludeAll {
		group := groups[name]
		if group == nil {
			t.Fatalf("group %q missing", name)
		}
		if got := strings.Join(toStringList(group["proxies"]), "|"); got != want {
			t.Errorf("group %q proxies = %s, want %s", name, got, want)
		}
		if group["include-all"] != nil || group["include-all-proxies"] != nil {
			t.Errorf("group %q still includes every proxy: %v", name, group)
		}
	}
	for _, name := range []string{"🔁 非港轮询", "非港", "CF", clientprofile.FetchGroup} {
		if groups[name]["include-all-providers"] != true {
			t.Errorf("group %q lost the profile's providers: %v", name, groups[name])
		}
	}
	for _, name := range []string{"美日", "重复", "空", "空回退", "手选"} {
		if _, set := groups[name]["include-all-providers"]; set {
			t.Errorf("group %q gained providers it did not ask for: %v", name, groups[name])
		}
	}
	// Run-time options Mihomo applies to every member stay on the group.
	if lb := groups["🔁 非港轮询"]; lb["exclude-filter"] != "港" || lb["exclude-type"] != "Direct" {
		t.Errorf("load-balance lost its run-time filters: %v", lb)
	}
	if groups["非港"]["filter"] != "^(?!.*港).*$" {
		t.Errorf("filter for the providers was dropped: %v", groups["非港"])
	}
}

func TestClientLayerIncludeAllSkipsServerNodes(t *testing.T) {
	repository := clientTestRepository(t)
	second := chainNodeRecord(t, "n2", "bbbbbbbbbbbbbbbbbbbb")
	repository.nodes = append(repository.nodes, second)
	repository.candidates = append(repository.candidates, store.GroupNodeCandidate{NodeConfigRecord: second})
	repository.groups[0].SourceSpecJSON = `{"node_ids":["n1","n2"]}`
	compiler, err := NewCompiler(repository, plaintextCipher{})
	if err != nil {
		t.Fatal(err)
	}
	compiler.SetClientSource(staticClientSource{document: includeAllProfile()})
	compiler.SetClientOptional(true)
	compiled, err := compiler.Compile(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if compiled.ClientLayerError != "" {
		t.Fatalf("client layer left out: %s", compiled.ClientLayerError)
	}
	document := decodeDocument(t, compiled.YAML)
	serverNodes := 0
	for _, entry := range listOf(document["proxies"]) {
		if strings.HasPrefix(entryName(entry), "hx-node-") {
			serverNodes++
		}
	}
	if serverNodes < 2 {
		t.Fatalf("the merged document must hold server nodes for this test, got %d", serverNodes)
	}
	assertIncludeAllLimited(t, document)
	for name, group := range groupsByName(document) {
		if _, profileGroup := wantIncludeAll[name]; !profileGroup {
			continue
		}
		for _, member := range toStringList(group["proxies"]) {
			if strings.HasPrefix(member, "hx-") {
				t.Fatalf("group %q reaches hx-pxy's own %q", name, member)
			}
		}
	}
	validateWithMihomo(t, compiled.YAML)
}

// The client profile (nothing but the profile's proxies in the document)
// gets the very lists Mihomo itself would have expanded include-all into.
func TestClientIncludeAllMatchesMihomoOnProfileOnlyDocument(t *testing.T) {
	compiler, err := NewCompiler(chainRepository{}, plaintextCipher{})
	if err != nil {
		t.Fatal(err)
	}
	profile := includeAllProfile()
	compiler.SetClientSource(staticClientSource{document: profile})
	compiled, err := compiler.Compile(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	document := decodeDocument(t, compiled.YAML)
	if got, want := len(listOf(document["proxies"])), len(listOf(profile.Config["proxies"])); got != want {
		t.Fatalf("profile-only document has %d proxies, want the profile's %d", got, want)
	}
	assertIncludeAllLimited(t, document)
	// The profile document itself is left as it was.
	first := listOf(profile.Config["proxy-groups"])[0].(map[string]any)
	if first["include-all"] != true || first["proxies"] != nil {
		t.Fatalf("the profile's group was modified: %v", first)
	}
	validateWithMihomo(t, compiled.YAML)
}

func TestLimitIncludeAllRejectsBadFilter(t *testing.T) {
	_, err := limitIncludeAll(map[string]any{"name": "坏", "type": "select", "include-all": true, "filter": "(?<"},
		includeAllScope{proxies: []string{"a"}})
	if err == nil || !strings.Contains(err.Error(), "坏") {
		t.Fatalf("err = %v, want the group named", err)
	}
	plain := map[string]any{"name": "p", "type": "select", "proxies": []any{"a"}}
	if got, _ := limitIncludeAll(plain, includeAllScope{proxies: []string{"a", "b"}}); got.(map[string]any)["proxies"].([]any)[0] != "a" ||
		len(got.(map[string]any)["proxies"].([]any)) != 1 {
		t.Fatalf("group without include-all changed: %v", got)
	}
}

// validateWithMihomo runs `mihomo -t` on the document when a binary is on
// PATH, so the rewritten groups (explicit names, COMPATIBLE fallback,
// include-all-providers) are proven loadable.
func validateWithMihomo(t *testing.T, config []byte) {
	t.Helper()
	binary, err := exec.LookPath("mihomo")
	if err != nil {
		return
	}
	directory := t.TempDir()
	if err := os.WriteFile(filepath.Join(directory, "sub.yaml"), []byte("proxies: []\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(directory, "config.yaml")
	if err := os.WriteFile(configPath, config, 0o600); err != nil {
		t.Fatal(err)
	}
	output, err := exec.Command(binary, "-t", "-d", directory, "-f", configPath).CombinedOutput()
	if err != nil {
		t.Fatalf("Mihomo rejected the merged document: %v\n%s", err, output)
	}
}

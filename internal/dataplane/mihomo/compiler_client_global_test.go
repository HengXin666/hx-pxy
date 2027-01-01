package mihomo

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

func globalProfile() clientprofile.Document {
	document := clientTestDocument()
	document.Config["proxies"] = []any{
		map[string]any{"name": "剩余流量：356.36 GB", "type": "socks5", "server": "127.0.0.9", "port": 1080},
		map[string]any{"name": "套餐到期：2027-04-03", "type": "socks5", "server": "127.0.0.9", "port": 1080},
		map[string]any{"name": "🇯🇵日本01", "type": "socks5", "server": "127.0.0.9", "port": 1080},
		map[string]any{"name": "香港01", "type": "socks5", "server": "127.0.0.9", "port": 1080},
	}
	document.Config["proxy-groups"] = []any{map[string]any{"name": "节点选择", "type": "select", "proxies": []any{"香港01", "🇯🇵日本01"}}}
	return document
}

func compileGlobal(t *testing.T, document clientprofile.Document) (map[string]any, Compiled) {
	t.Helper()
	compiler, err := NewCompiler(clientTestRepository(t), plaintextCipher{})
	if err != nil {
		t.Fatal(err)
	}
	compiler.SetClientSource(staticClientSource{document: document})
	compiled, err := compiler.Compile(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return decodeDocument(t, compiled.YAML), compiled
}

func TestClientGlobalListsGroupsEgressAndProfileProxiesOnly(t *testing.T) {
	document, compiled := compileGlobal(t, globalProfile())
	global := groupsByName(document)["GLOBAL"]
	if global == nil {
		t.Fatal("the client document has no GLOBAL")
	}
	got := toStringList(global["proxies"])
	want := []string{"DIRECT", "REJECT", "节点选择", "hx-exit", "🇯🇵日本01", "香港01"}
	if !slices.Equal(got, want) {
		t.Fatalf("GLOBAL = %v, want %v", got, want)
	}
	for _, name := range got {
		if strings.HasPrefix(name, "hx-node-") || clientprofile.HiddenGroup(name) {
			t.Fatalf("GLOBAL offers %q", name)
		}
	}
	if !slices.Equal(compiled.ClientEgressGroups, []string{"hx-exit"}) {
		t.Fatalf("egress groups = %v", compiled.ClientEgressGroups)
	}
	validateWithMihomo(t, compiled.YAML)
}

func TestClientGlobalKeepsTheProfilesOwn(t *testing.T) {
	profile := globalProfile()
	groups := profile.Config["proxy-groups"].([]any)
	profile.Config["proxy-groups"] = append(groups, map[string]any{"name": "GLOBAL", "type": "select", "proxies": []any{"节点选择"}})
	document, compiled := compileGlobal(t, profile)
	count := 0
	for _, entry := range listOf(document["proxy-groups"]) {
		if entryName(entry) == "GLOBAL" {
			count++
			if got := toStringList(entry.(map[string]any)["proxies"]); !slices.Equal(got, []string{"节点选择"}) {
				t.Fatalf("the profile's GLOBAL was rewritten: %v", got)
			}
		}
	}
	if count != 1 {
		t.Fatalf("%d GLOBAL groups", count)
	}
	validateWithMihomo(t, compiled.YAML)
}

func TestAnnotateMembers(t *testing.T) {
	groups := []clientprofile.Group{{Name: "GLOBAL", All: []clientprofile.GroupMember{
		{Name: "DIRECT", Type: "direct"}, {Name: "节点选择", Type: "select"}, {Name: "hx-exit", Type: "select"},
		{Name: "hx-node-abc", Type: "vless"}, {Name: "🇯🇵日本01", Type: "vless"}, {Name: "剩余流量：356.36 GB", Type: "ss"},
	}}}
	got := annotateMembers(groups, []string{"节点选择"}, []string{"hx-exit"})[0].All
	want := []struct {
		origin, region string
		placeholder    bool
	}{{"builtin", "", false}, {"group", "", false}, {"egress", "", false}, {"egress", "", false}, {"proxy", "JP", false}, {"proxy", "", true}}
	for i, member := range got {
		if member.Origin != want[i].origin || member.Region != want[i].region || member.Placeholder != want[i].placeholder {
			t.Errorf("%s = %q %q %v, want %v", member.Name, member.Origin, member.Region, member.Placeholder, want[i])
		}
	}
}

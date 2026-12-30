package mihomo

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

func pcdnDocument() clientprofile.Document {
	document := clientTestDocument()
	document.BlockPCDN = true
	document.Config["rules"] = []any{"DOMAIN-SUFFIX,bilivideo.com,DIRECT", "DOMAIN-KEYWORD,bilibili,DIRECT",
		"DOMAIN-SUFFIX,example.com,节点选择", "MATCH,节点选择"}
	document.RuleSources = []string{"global:merge", "global:merge", "enhancement:rules", "profile"}
	return document
}

// The PCDN block comes right after the client's own process rules, before
// the profile's DIRECT rules for the same sites, and is one inline rule set.
func TestPCDNBlockGoesBeforeTheProfileRules(t *testing.T) {
	got, compiled := compileFresh(t, pcdnDocument())
	rules := toStringList(got["rules"])
	want := []string{clientProcessRule, clientTunnelRule, pcdnRule, "DOMAIN-SUFFIX,bilivideo.com,DIRECT"}
	if !slices.Equal(rules[:len(want)], want) {
		t.Fatalf("rules = %v\nwant prefix %v", rules, want)
	}
	if source := compiled.ClientRuleSources[2]; source != clientprofile.SourceClient {
		t.Fatalf("pcdn rule source = %q", source)
	}
	provider := got["rule-providers"].(map[string]any)[pcdnProvider].(map[string]any)
	payload := toStringList(provider["payload"])
	if provider["type"] != "inline" || provider["behavior"] != "classical" || len(payload) != len(pcdnPayload) ||
		!slices.Contains(payload, "DOMAIN-SUFFIX,solseed.cn") {
		t.Fatalf("hx-pcdn = %v", provider)
	}
}

func TestPCDNBlockOffKeepsTheDocument(t *testing.T) {
	document := pcdnDocument()
	document.BlockPCDN = false
	got, _ := compileFresh(t, document)
	if slices.Contains(toStringList(got["rules"]), pcdnRule) {
		t.Fatalf("rules = %v, want no %s", got["rules"], pcdnRule)
	}
	if _, ok := got["rule-providers"].(map[string]any)[pcdnProvider]; ok {
		t.Fatal("hx-pcdn provider present with the block off")
	}
}

// The service role compiles the block too.
func TestPCDNBlockInTheServiceRole(t *testing.T) {
	document := serviceRoleDocument()
	document.BlockPCDN = true
	_, out := compileCoexist(t, document, nil, true)
	if !slices.Contains(toStringList(out["rules"]), pcdnRule) {
		t.Fatalf("service role rules = %v, want %s", out["rules"], pcdnRule)
	}
}

func TestPCDNProviderNameIsOwned(t *testing.T) {
	document := pcdnDocument()
	document.Config["rule-providers"] = map[string]any{pcdnProvider: map[string]any{"type": "inline", "behavior": "domain"}}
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

// The list rejects the PCDN edges seen on the owner's machine and none of
// the main CDN or site hosts (matched the way Mihomo matches these types).
func TestPCDNListBlocksOnlyPCDN(t *testing.T) {
	blocked := []string{"ali-edge-v2.solseed.cn", "x.edge.mountaintoys.cn", "xy1x2x3x4xy.mcdn.bilivideo.cn",
		"abc.v1d.szbdyd.com", "upos-sz-302ppio.bilivideo.com", "x-pcdn-1.biliapi.net", "p2pchunk-ws.douyucdn.cn",
		"abc-p2p-v2.pull.yximgs.com", "seeds-open.xycdn.com"}
	kept := []string{"www.bilibili.com", "api.bilibili.com", "upos-sz-mirrorali.bilivideo.com", "cn-gddg-ct-01-01.bilivideo.com",
		"i0.hdslb.com", "s1.hdslb.com", "api.biliapi.net", "www.douyu.com", "hls3a.douyucdn.cn", "www.iqiyi.com",
		"v.youku.com", "www.kuaishou.com", "qq.com", "v.qq.com", "y.qq.com", "www.huya.com", "www.ximalaya.com",
		"fdfs.xmcdn.com", "www.mgtv.com", "tv.sohu.com", "github.com"}
	for _, host := range blocked {
		if pcdnDomainRule(host) == "" {
			t.Errorf("%s is not blocked", host)
		}
	}
	for _, host := range kept {
		if rule := pcdnDomainRule(host); rule != "" {
			t.Errorf("%s is blocked by %s", host, rule)
		}
	}
}

// pcdnDomainRule is the first DOMAIN / DOMAIN-SUFFIX / DOMAIN-REGEX line of
// the list matching host; port rules are left to Mihomo.
func pcdnDomainRule(host string) string {
	for _, rule := range pcdnPayload {
		kind, value, _ := strings.Cut(rule, ",")
		switch kind {
		case "DOMAIN":
			if host == value {
				return rule
			}
		case "DOMAIN-SUFFIX":
			if host == value || strings.HasSuffix(host, "."+value) {
				return rule
			}
		case "DOMAIN-REGEX":
			if regexp.MustCompile(value).MatchString(host) {
				return rule
			}
		}
	}
	return ""
}

// Mihomo accepts the compiled list (`mihomo -t`), when it is on PATH.
func TestPCDNBlockValidatesWithMihomo(t *testing.T) {
	binary, err := exec.LookPath("mihomo")
	if err != nil {
		t.Skip("mihomo is not available")
	}
	compiled, _ := compileCoexist(t, pcdnDocument(), nil, true)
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

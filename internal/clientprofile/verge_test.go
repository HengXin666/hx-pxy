package clientprofile

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseVergeFixture(t *testing.T) {
	parsed, err := ParseVergeDirectory(filepath.Join("testdata", "verge"))
	if err != nil {
		t.Fatal(err)
	}
	if len(parsed.Profiles) != 2 {
		t.Fatalf("profiles = %d, want 2 (remote + local; the escaping one skipped)", len(parsed.Profiles))
	}
	remote := parsed.Profiles[0]
	if remote.UID != "Rremote01" || remote.Name != "示例云" || remote.Type != ProfileRemote || remote.URL == "" {
		t.Fatalf("remote = %+v", remote)
	}
	if len(remote.Layers) != 5 || remote.AutoUpdateMinutes != 1440 {
		t.Fatalf("remote layers = %d interval = %d", len(remote.Layers), remote.AutoUpdateMinutes)
	}
	if remote.Usage == nil || remote.Usage.Total != 1000 || remote.Usage.Expire == nil {
		t.Fatalf("usage = %+v", remote.Usage)
	}
	if len(remote.Selected) != 1 || remote.Selected[0].Group != "节点选择" || remote.Selected[0].Now != "日本01" {
		t.Fatalf("selected = %+v", remote.Selected)
	}
	if !strings.Contains(parsed.Global[KindMerge], "global.example") || parsed.Global[KindScript] == "" {
		t.Fatalf("globals = %v", parsed.Global)
	}
	if parsed.Ports == nil || *parsed.Ports != (Ports{Mixed: 12333, Socks: 2333}) {
		t.Fatalf("ports = %+v (http is disabled in the fixture)", parsed.Ports)
	}
	if parsed.SystemProxy == nil || !*parsed.SystemProxy || parsed.TUN == nil || *parsed.TUN {
		t.Fatal("verge.yaml switches not read")
	}
	joined := strings.Join(parsed.Skipped, "\n")
	if !strings.Contains(joined, "Lbroken") || !strings.Contains(joined, "missingRules") {
		t.Fatalf("skipped = %v", parsed.Skipped)
	}
	if strings.Contains(joined, "token=") {
		t.Fatal("a skipped reason carries a URL")
	}
}

func TestImportVergeIsIdempotentAndActivates(t *testing.T) {
	service, dataplane, _ := newTestService(t)
	directory, _ := filepath.Abs(filepath.Join("testdata", "verge"))
	ctx := context.Background()
	first, err := service.ImportVerge(ctx, directory, nil)
	if err != nil {
		t.Fatal(err)
	}
	if first.Profiles != 2 || first.Enhancements != 7 || first.Active == "" {
		t.Fatalf("first import = %+v", first)
	}
	second, err := service.ImportVerge(ctx, directory, nil)
	if err != nil {
		t.Fatal(err)
	}
	if second.Active != first.Active {
		t.Fatalf("re-import changed the active id %s -> %s", first.Active, second.Active)
	}
	list, err := service.ListProfiles(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 2 || list.Active != first.Active {
		t.Fatalf("profiles after re-import = %+v", list)
	}
	if strings.Contains(list.Items[0].URLMasked, "token") {
		t.Fatalf("masked url leaks the token: %s", list.Items[0].URLMasked)
	}
	settings, _ := service.Settings(ctx)
	if settings.Ports.Mixed != 12333 || settings.Ports.Socks != 2333 {
		t.Fatalf("ports = %+v", settings.Ports)
	}
	if dataplane.selections["节点选择"] != "日本01" {
		t.Fatalf("selection not restored after apply: %v", dataplane.selections)
	}
	last := dataplane.applied[len(dataplane.applied)-1]
	rules := toStrings(last.Config["rules"])
	if rules[0] != "DOMAIN-SUFFIX,bilibili.com,DIRECT" || rules[len(rules)-2] != "DOMAIN-SUFFIX,global.example,DIRECT" {
		t.Fatalf("applied rules = %v", rules)
	}
}

// TestImportVergeSample runs against a real Verge directory when
// HX_PXY_VERGE_SAMPLE points at one. It logs counts only: the sample holds
// subscription URLs and node credentials.
func TestImportVergeSample(t *testing.T) {
	directory := os.Getenv("HX_PXY_VERGE_SAMPLE")
	if directory == "" {
		t.Skip("HX_PXY_VERGE_SAMPLE not set")
	}
	parsed, err := ParseVergeDirectory(directory)
	if err != nil {
		t.Fatal(err)
	}
	for _, profile := range parsed.Profiles {
		document, err := Compose(context.Background(), ComposeInput{
			ProfileName: profile.Name, Content: profile.Content, ProfileLayers: profile.Layers,
			GlobalLayers: parsed.Global, ClientSettings: DefaultSettings(),
		})
		if err != nil {
			t.Fatalf("compose profile %s: %v", profile.UID, err)
		}
		t.Logf("profile %s: type=%s layers=%d selected=%d proxies=%d groups=%d rules=%d",
			profile.UID, profile.Type, len(profile.Layers), len(profile.Selected),
			len(asList(document.Config["proxies"])), len(asList(document.Config["proxy-groups"])), len(asList(document.Config["rules"])))
	}
	service, _, _ := newTestService(t)
	result, err := service.ImportVerge(context.Background(), directory, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("import: profiles=%d enhancements=%d active_set=%t skipped=%d", result.Profiles, result.Enhancements, result.Active != "", len(result.Skipped))
	for _, reason := range result.Skipped {
		if strings.Contains(reason, "://") {
			t.Fatal("a skipped reason carries a URL")
		}
		t.Logf("skipped: %s", reason)
	}
}

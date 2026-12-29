package clientprofile

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

// listConverter stands in for the data plane's converter: every non-empty
// line is one node named after it.
type listConverter struct{ err error }

func (c listConverter) ConvertNodes(content []byte) (ConvertedNodes, error) {
	if c.err != nil {
		return ConvertedNodes{}, c.err
	}
	result := ConvertedNodes{Format: "uri-list"}
	for _, line := range strings.Split(strings.TrimSpace(string(content)), "\n") {
		if strings.HasPrefix(line, "bad://") {
			result.Skipped++
			continue
		}
		result.Proxies = append(result.Proxies, map[string]any{"name": line, "type": "ss", "server": "203.0.113.1", "port": 443})
	}
	return result, nil
}

func groupNamed(t *testing.T, config map[string]any, name string) map[string]any {
	t.Helper()
	for _, entry := range asList(config["proxy-groups"]) {
		if group, ok := entry.(map[string]any); ok && group["name"] == name {
			return group
		}
	}
	t.Fatalf("no group %q in %v", name, config["proxy-groups"])
	return nil
}

func TestNodeListBecomesRoutableProfile(t *testing.T) {
	service, _, _ := newTestService(t, WithNodeConverter(listConverter{}))
	stored, err := service.prepareContent([]byte("ss://a\nss://a\nbad://x\n节点选择\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := SourceFormatOf(stored); got != "uri-list" {
		t.Fatalf("source format = %q", got)
	}
	if !strings.HasPrefix(string(stored), "# hx-pxy: converted from uri-list, 3 nodes, 1 skipped\n") {
		t.Fatalf("header = %q", strings.SplitN(string(stored), "\n", 2)[0])
	}
	config, err := ParseConfig(stored)
	if err != nil {
		t.Fatal(err)
	}
	selectGroup := groupNamed(t, config, DefaultSelectGroup)
	want := []any{DefaultAutoGroup, "ss://a", "ss://a 2", "节点选择 2", "DIRECT"}
	if !reflect.DeepEqual(selectGroup["proxies"], want) {
		t.Fatalf("select members = %v, want %v", selectGroup["proxies"], want)
	}
	if auto := groupNamed(t, config, DefaultAutoGroup); auto["type"] != "url-test" || len(asList(auto["proxies"])) != 3 {
		t.Fatalf("auto group = %v", auto)
	}
	rules := asList(config["rules"])
	if len(rules) == 0 || rules[len(rules)-1] != "MATCH,"+DefaultSelectGroup {
		t.Fatalf("rules = %v", rules)
	}
	// the compiled document is what the data plane gets
	document, err := Compose(context.Background(), ComposeInput{ProfileName: "x", Content: stored})
	if err != nil {
		t.Fatal(err)
	}
	if len(asList(document.Config["proxies"])) != 3 {
		t.Fatalf("composed proxies = %v", document.Config["proxies"])
	}
}

func TestProxiesOnlyYAMLKeepsNativeFields(t *testing.T) {
	service, _, _ := newTestService(t) // no converter needed: the YAML already has Mihomo proxies
	content := "dns: {enable: true}\nproxies:\n  - {name: hk, type: vless, server: 203.0.113.2, port: 443, uuid: u, flow: xtls-rprx-vision}\n"
	stored, err := service.prepareContent([]byte(content))
	if err != nil {
		t.Fatal(err)
	}
	if SourceFormatOf(stored) != "clash-proxies" {
		t.Fatalf("source format = %q", SourceFormatOf(stored))
	}
	config, _ := ParseConfig(stored)
	proxy := asList(config["proxies"])[0].(map[string]any)
	if proxy["flow"] != "xtls-rprx-vision" || config["dns"] == nil {
		t.Fatalf("native fields lost: %v", config)
	}
	groupNamed(t, config, DefaultSelectGroup)
}

func TestCompleteOrEmptyDocumentsAreKept(t *testing.T) {
	service, _, _ := newTestService(t, WithNodeConverter(listConverter{err: errors.New("must not be called")}))
	for _, content := range []string{
		"proxies: [{name: a, type: ss}]\nrules: [MATCH,DIRECT]\n",
		"proxy-providers: {p: {type: http, url: 'https://example.com'}}\nproxies: [{name: a, type: ss}]\n",
		"mixed-port: 7890\n",
		"",
	} {
		stored, err := service.prepareContent([]byte(content))
		if err != nil || string(stored) != content || SourceFormatOf(stored) != SourceFormatClash {
			t.Fatalf("%q -> %q, %v", content, stored, err)
		}
	}
}

func TestUnusableSubscriptionIsACompileError(t *testing.T) {
	cases := []struct {
		converter NodeConverter
		content   string
	}{
		{nil, "dm1lc3M6Ly8=\n"},                              // no converter, not YAML mapping
		{listConverter{err: errors.New("unsupported")}, "x"}, // not a node list either
		{listConverter{}, "bad://only\n"},                    // nothing usable
	}
	for _, c := range cases {
		options := []Option{}
		if c.converter != nil {
			options = append(options, WithNodeConverter(c.converter))
		}
		service, _, _ := newTestService(t, options...)
		_, err := service.prepareContent([]byte(c.content))
		var compileErr *CompileError
		if !errors.As(err, &compileErr) {
			t.Fatalf("%q: err = %v, want compile error", c.content, err)
		}
	}
}

func TestRemoteProfileTakesServerNameAndInterval(t *testing.T) {
	fetcher := &scriptedFetcher{}
	at := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	service, _, _ := newTestService(t, WithFetcher(fetcher), WithNodeConverter(listConverter{}), WithClock(func() time.Time { return at }))
	ctx := context.Background()

	fetcher.direct = func() (Fetched, error) {
		return Fetched{Content: []byte("ss://hk\n"), Title: "良心云", UpdateHours: 12}, nil
	}
	view, err := service.CreateProfile(ctx, CreateProfileRequest{Type: "remote", URL: "https://sub.example.com/api?token=t"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if view.Name != "良心云" || view.AutoUpdateMinutes != 720 || view.SourceFormat != "uri-list" {
		t.Fatalf("view = %+v", view)
	}
	if view.NextUpdateAt == nil || !view.NextUpdateAt.Equal(at.Add(12*time.Hour)) {
		t.Fatalf("nextUpdateAt = %v", view.NextUpdateAt)
	}

	fetcher.direct = answer("rules: [MATCH,DIRECT]\n")
	zero := 0
	view, err = service.CreateProfile(ctx, CreateProfileRequest{Type: "remote", URL: "https://www.example.org/s", AutoUpdateMinutes: &zero}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if view.Name != "example.org" || view.AutoUpdateMinutes != 0 || view.NextUpdateAt != nil || view.SourceFormat != SourceFormatClash {
		t.Fatalf("view = %+v", view)
	}

	view, err = service.CreateProfile(ctx, CreateProfileRequest{Type: "remote", URL: "https://example.net/s"}, nil)
	if err != nil || view.AutoUpdateMinutes != DefaultAutoUpdateMinutes {
		t.Fatalf("default interval: %+v, %v", view, err)
	}

	if _, err := service.CreateProfile(ctx, CreateProfileRequest{Type: "local", Content: "rules: []\n"}, nil); !errors.Is(err, ErrInvalid) {
		t.Fatalf("local without name: %v", err)
	}
}

func TestRefreshConvertsAndKeepsPreviousOnGarbage(t *testing.T) {
	fetcher := &scriptedFetcher{direct: answer("ss://a\n")}
	service, _, _ := newTestService(t, WithFetcher(fetcher), WithNodeConverter(listConverter{}))
	ctx := context.Background()
	view, err := service.CreateProfile(ctx, CreateProfileRequest{Name: "r", Type: "remote", URL: "https://example.com/s"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	fetcher.direct = answer("bad://x\n")
	view, err = service.RefreshProfile(ctx, view.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if view.LastError == "" || view.SourceFormat != "uri-list" {
		t.Fatalf("refresh with no usable node: %+v", view)
	}
	content, err := service.ProfileContent(ctx, view.ID)
	if err != nil || !strings.Contains(string(content), "ss://a") {
		t.Fatalf("previous content not kept: %q %v", content, err)
	}
}

func TestProfileTitleHeaders(t *testing.T) {
	cases := []struct{ title, disposition, want string }{
		{"良心云", "", "良心云"},
		{"base64:6Imv5b+D5LqR", "", "良心云"},
		{"", `attachment; filename="My Sub.yaml"`, "My Sub"},
		{"", `attachment; filename*=UTF-8''%E8%89%AF%E5%BF%83%E4%BA%91.yml`, "良心云"},
		{"base64:!!", "", ""},
		{"", "garbage;;", ""},
	}
	for _, c := range cases {
		if got := profileTitle(c.title, c.disposition); got != c.want {
			t.Fatalf("profileTitle(%q, %q) = %q, want %q", c.title, c.disposition, got, c.want)
		}
	}
	if updateHours("24") != 24 || updateHours("x") != 0 || updateHours("-1") != 0 {
		t.Fatal("updateHours")
	}
}

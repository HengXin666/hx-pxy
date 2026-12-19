package clientprofile

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/secret"
)

const groupsProfile = `proxies:
  - {name: a, type: socks5, server: 127.0.0.1, port: 1}
  - {name: b, type: socks5, server: 127.0.0.1, port: 2, dialer-proxy: 中转}
proxy-groups:
  - {name: 节点选择, type: select, proxies: [自动, a]}
  - {name: 自动, type: url-test, proxies: [a]}
  - {name: 中转, type: select, proxies: [a]}
  - {name: 广告, type: select, proxies: [REJECT, DIRECT]}
  - {name: 多余, type: select, proxies: [a, b]}
rules:
  - DOMAIN-SUFFIX,ads.example,广告
  - AND,((NETWORK,UDP),(DST-PORT,443)),节点选择
  - MATCH,节点选择
`

func activeGroupsProfile(t *testing.T, service *Service) ProfileView {
	t.Helper()
	view := createLocal(t, service, "g", groupsProfile)
	if err := service.ActivateProfile(context.Background(), view.ID, nil); err != nil {
		t.Fatal(err)
	}
	return view
}

func TestHiddenGroupsPersistPerProfile(t *testing.T) {
	service, _, database := newTestService(t)
	ctx := context.Background()
	first := activeGroupsProfile(t, service)
	revision := service.Revision()
	hidden, err := service.SetGroupHidden(ctx, "多余", true, nil)
	if err != nil || hidden.Profile != first.ID || len(hidden.Names) != 1 || service.Revision() != revision+1 {
		t.Fatalf("hide: %+v %v (revision %d -> %d)", hidden, err, revision, service.Revision())
	}
	if _, err := service.SetGroupHidden(ctx, "没有这个组", true, nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("hiding a missing group: %v", err)
	}
	groups, _ := service.Groups(ctx)
	for _, group := range groups {
		if group.UserHidden != (group.Name == "多余") {
			t.Fatalf("group %s userHidden=%v", group.Name, group.UserHidden)
		}
	}
	// a new service on the same database (a daemon restart) sees the same list
	box, _ := secret.New(make([]byte, 32))
	again, err := NewService(database, box)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := again.HiddenGroups(ctx); len(got.Names) != 1 || got.Names[0] != "多余" {
		t.Fatalf("after restart: %+v", got)
	}
	// another profile has its own (empty) list
	second := createLocal(t, service, "other", groupsProfile)
	if err := service.ActivateProfile(ctx, second.ID, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := service.HiddenGroups(ctx); got.Profile != second.ID || len(got.Names) != 0 {
		t.Fatalf("second profile: %+v", got)
	}
	if err := service.ActivateProfile(ctx, first.ID, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := service.SetGroupHidden(ctx, "多余", false, nil); len(got.Names) != 0 {
		t.Fatalf("show again: %+v", got)
	}
}

func TestDeleteGroupRefusesReferencedGroups(t *testing.T) {
	service, _, _ := newTestService(t)
	ctx := context.Background()
	view := activeGroupsProfile(t, service)
	for group, want := range map[string][]GroupReference{
		"节点选择": {{"rule", "AND,((NETWORK,UDP),(DST-PORT,443)),节点选择"}, {"rule", "MATCH,节点选择"}},
		"自动":   {{"group", "节点选择"}},
		"中转":   {{"proxy", "b"}},
		"广告":   {{"rule", "DOMAIN-SUFFIX,ads.example,广告"}},
	} {
		revision := service.Revision()
		_, err := service.DeleteGroup(ctx, group, nil)
		var referenced *GroupReferencedError
		if !errors.As(err, &referenced) || referenced.Total != len(want) {
			t.Fatalf("%s: err = %v", group, err)
		}
		for index, ref := range want {
			if referenced.References[index] != ref {
				t.Fatalf("%s: refs = %+v, want %+v", group, referenced.References, want)
			}
		}
		if service.Revision() != revision {
			t.Fatalf("%s: a refused delete changed the revision", group)
		}
	}
	if layer, _ := service.Enhancement(ctx, view.ID, KindGroups); layer != "" {
		t.Fatalf("a refused delete wrote the layer: %q", layer)
	}
	if _, err := service.DeleteGroup(ctx, "GLOBAL", nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GLOBAL: %v", err)
	}
}

func TestDeleteGroupWritesTheGroupsLayer(t *testing.T) {
	service, dataplane, _ := newTestService(t)
	ctx := context.Background()
	view := activeGroupsProfile(t, service)
	if err := service.SaveEnhancement(ctx, view.ID, KindGroups, "# mine\nprepend: []\n", nil); err != nil {
		t.Fatal(err)
	}
	result, err := service.DeleteGroup(ctx, "多余", nil)
	if err != nil || result.Scope != view.ID || result.Kind != KindGroups {
		t.Fatalf("delete: %+v %v", result, err)
	}
	layer, _ := service.Enhancement(ctx, view.ID, KindGroups)
	if !strings.Contains(layer, "# mine") || !strings.Contains(layer, "delete:\n  - 多余") {
		t.Fatalf("layer = %q", layer)
	}
	last := dataplane.applied[len(dataplane.applied)-1]
	if hasGroup(last.Config, "多余") {
		t.Fatal("the applied document still has the group")
	}
	if _, err := service.DeleteGroup(ctx, "多余", nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete: %v", err)
	}
}

func TestAddSeqDelete(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"", "delete:\n  - x\n"},
		{"delete:\n", "delete:\n  - x\n"},
		{"delete: [a]\n", "delete:\n  - a\n  - x\n"},
		{"delete:\n  - x\n", "delete:\n  - x\n"},
		{"# keep\nappend: []\n", "# keep\nappend: []\ndelete:\n  - x\n"},
	} {
		got, err := addSeqDelete(tc.in, "x")
		if err != nil || got != tc.want {
			t.Fatalf("addSeqDelete(%q) = %q, %v; want %q", tc.in, got, err, tc.want)
		}
	}
	if _, err := addSeqDelete("- a\n", "x"); err == nil {
		t.Fatal("a list layer must be refused")
	}
}

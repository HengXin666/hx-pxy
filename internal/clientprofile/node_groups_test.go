package clientprofile

import (
	"context"
	"errors"
	"testing"
)

func TestNodeGroupLifecycle(t *testing.T) {
	service, _, _ := newTestService(t)
	ctx := context.Background()
	view := activeTopologyProfile(t, service)
	group, err := service.PutNodeGroup(ctx, NodeGroup{Name: "我的美国", Type: "url-test", Proxies: []string{"us1", " us2"}, Tolerance: 50}, nil)
	if err != nil || group.URL != defaultTestURL || group.Interval != defaultTestInterval || group.Proxies[1] != "us2" {
		t.Fatalf("put = %+v %v", group, err)
	}
	document, _ := service.ClientDocument(ctx)
	if !hasGroup(document.Config, "我的美国") {
		t.Fatalf("group missing from the compiled config")
	}
	// the new group is a rule target, and the topology marks it as the user's
	if _, err := service.RetargetRule(ctx, "DOMAIN-SUFFIX,openai.com,AI", "我的美国", nil); err != nil {
		t.Fatal(err)
	}
	topology, _ := service.Topology(ctx, TopologyQuery{Target: "我的美国"})
	if topology.Total != 1 || !topology.Groups["我的美国"].User || topology.Groups["我的美国"].Type != "url-test" {
		t.Fatalf("topology = %+v", topology)
	}
	// replacing keeps one entry; switching to fallback drops url-test's tolerance
	if _, err := service.PutNodeGroup(ctx, NodeGroup{Name: "我的美国", Type: "fallback", Proxies: []string{"us2", "us1"}, Tolerance: 50}, nil); err != nil {
		t.Fatal(err)
	}
	groups, _ := service.NodeGroups(ctx)
	if len(groups) != 1 || groups[0].Type != "fallback" || groups[0].Tolerance != 0 || groups[0].Proxies[0] != "us2" {
		t.Fatalf("groups = %+v", groups)
	}
	var referenced *GroupReferencedError
	if err := service.DeleteNodeGroup(ctx, "我的美国", nil); !errors.As(err, &referenced) || referenced.Total != 1 {
		t.Fatalf("delete while a rule uses it: %v", err)
	}
	if _, err := service.RetargetRule(ctx, "DOMAIN-SUFFIX,openai.com,我的美国", "", nil); err != nil {
		t.Fatal(err)
	}
	if err := service.DeleteNodeGroup(ctx, "我的美国", nil); err != nil {
		t.Fatal(err)
	}
	if groups, _ := service.NodeGroups(ctx); len(groups) != 0 {
		t.Fatalf("after delete = %+v", groups)
	}
	if err := service.DeleteNodeGroup(ctx, "AI", nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleting a profile group through node groups: %v", err)
	}
	if layer, _ := service.Enhancement(ctx, view.ID, KindGroups); layer == "" {
		t.Fatalf("the groups layer should still exist (empty prepend)")
	}
}

func TestNodeGroupRefusals(t *testing.T) {
	service, _, _ := newTestService(t)
	ctx := context.Background()
	view := activeTopologyProfile(t, service)
	var compile *CompileError
	for name, group := range map[string]NodeGroup{
		"taken":        {Name: "AI", Type: "select", Proxies: []string{"us1"}},
		"node name":    {Name: "us1", Type: "select", Proxies: []string{"us2"}},
		"bad type":     {Name: "x", Type: "relay", Proxies: []string{"us1"}},
		"no members":   {Name: "x", Type: "select"},
		"self":         {Name: "x", Type: "select", Proxies: []string{"x"}},
		"repeated":     {Name: "x", Type: "select", Proxies: []string{"us1", "us1"}},
		"missing":      {Name: "x", Type: "select", Proxies: []string{"nope"}},
		"bad url":      {Name: "x", Type: "url-test", Proxies: []string{"us1"}, URL: "file:///etc/passwd"},
		"bad strategy": {Name: "x", Type: "load-balance", Proxies: []string{"us1"}, Strategy: "random"},
		"built-in":     {Name: "DIRECT", Type: "select", Proxies: []string{"us1"}},
		"comma":        {Name: "a,b", Type: "select", Proxies: []string{"us1"}},
	} {
		_, err := service.PutNodeGroup(ctx, group, nil)
		if !errors.Is(err, ErrInvalid) && !(errors.As(err, &compile) && compile.Code == "name_conflict") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if layer, _ := service.Enhancement(ctx, view.ID, KindGroups); layer != "" {
		t.Errorf("a refused put wrote the layer: %q", layer)
	}
}

package main

import (
	"context"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/checkup"
	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

type fakeTriageRuntime struct {
	mode  clientprofile.Mode
	group string
	best  string
}

func (f *fakeTriageRuntime) SetMode(_ context.Context, mode clientprofile.Mode, _ *uint64) error {
	f.mode = mode
	return nil
}

func (f *fakeTriageRuntime) ExplainRoute(context.Context, clientprofile.ExplainRequest) (clientprofile.RouteExplanation, error) {
	return clientprofile.RouteExplanation{Exit: "HK 01", Chain: []clientprofile.RouteHop{{Name: "节点选择", Now: "HK 01"}}}, nil
}

func (f *fakeTriageRuntime) BestOfGroup(_ context.Context, group string, _ clientprofile.DelayRequest, _ *uint64) (clientprofile.BestResult, error) {
	f.group = group
	return clientprofile.BestResult{Group: group, Now: f.best}, nil
}

func TestTriageRepairs(t *testing.T) {
	registry := checkup.NewRegistry()
	runtime := &fakeTriageRuntime{best: "JP 01"}
	registerTriageRepairs(registry, runtime)
	if !registry.Has(checkup.ActionRuleMode) || !registry.Has(checkup.ActionBestNode) {
		t.Fatalf("actions %v", registry.Actions())
	}
	if err := selectBestNode(context.Background(), runtime); err != nil || runtime.group != "节点选择" {
		t.Fatalf("best node: %v, group %q", err, runtime.group)
	}
	runtime.best = ""
	if err := selectBestNode(context.Background(), runtime); err == nil {
		t.Fatal("no live member: want an error")
	}
}

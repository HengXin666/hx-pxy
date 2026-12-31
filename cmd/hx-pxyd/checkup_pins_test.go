package main

import (
	"context"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/checkup"
	"github.com/HengXin666/hx-pxy/internal/listener"
)

type fakeCheckupListeners struct {
	plan []listener.Repin
}

func (f *fakeCheckupListeners) RepinPlan(context.Context) ([]listener.Repin, error) {
	return f.plan, nil
}

func (f *fakeCheckupListeners) DeleteWithheld(context.Context, []string) ([]listener.Repin, error) {
	return nil, nil
}

func (f *fakeCheckupListeners) Repin(context.Context, []string) ([]listener.Repin, error) {
	return f.plan, nil
}

func TestPinFactsAndRepinRepair(t *testing.T) {
	listeners := &fakeCheckupListeners{plan: []listener.Repin{
		{ListenerName: "pq7965", OldNodeName: "https 129.153.93.183", NewNodeName: "美国LisaMNZ-rl"},
		{ListenerName: "ghost", OldNodeID: "node-gone", OldState: "missing"},
	}}
	facts, err := pinFacts{listeners: listeners}.PinFacts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []checkup.PinFact{
		{Listener: "pq7965", Node: "https 129.153.93.183", Replacement: "美国LisaMNZ-rl"},
		{Listener: "ghost", Node: "node-gone"},
	}
	if len(facts) != 2 || facts[0] != want[0] || facts[1] != want[1] {
		t.Fatalf("facts = %+v, want %+v", facts, want)
	}

	registry := checkup.NewRegistry()
	registerPinRepairs(registry, listeners)
	if !registry.Has(checkup.ActionRepinListeners) {
		t.Fatal("repin_listeners is not offered")
	}
}

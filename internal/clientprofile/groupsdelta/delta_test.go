package groupsdelta

import (
	"encoding/json"
	"fmt"
	"reflect"
	"testing"
)

func member(name string, delay int) GroupMember {
	return GroupMember{Name: name, Type: "vless", Delay: delay, Alive: delay > 0}
}

func roundTrip(t *testing.T, prev, next []Group) Delta {
	t.Helper()
	changes, order := Diff(prev, next)
	raw, err := json.Marshal(Delta{From: 1, Version: 2, Order: order, Changes: changes})
	if err != nil {
		t.Fatal(err)
	}
	var delta Delta
	if err := json.Unmarshal(raw, &delta); err != nil {
		t.Fatal(err)
	}
	if got := Apply(prev, delta); !reflect.DeepEqual(got, next) {
		t.Fatalf("applied delta\n got %+v\nwant %+v\nwire %s", got, next, raw)
	}
	return delta
}

func TestGroupsDeltaCarriesOnlyChangedMembers(t *testing.T) {
	prev := []Group{
		{Name: "pool", Type: "select", Now: "a", All: []GroupMember{member("a", 10), member("b", 0), member("c", 30)}},
		{Name: "GLOBAL", Type: "select", Now: "pool", All: []GroupMember{member("pool", 10)}},
	}
	next := []Group{
		{Name: "pool", Type: "select", Now: "a", All: []GroupMember{member("a", 10), member("b", 55), member("c", 30)}},
		prev[1],
	}
	delta := roundTrip(t, prev, next)
	if delta.Order != nil || len(delta.Changes) != 1 {
		t.Fatalf("want one change and no order: %+v", delta)
	}
	change := delta.Changes[0]
	if change.Head != nil || change.All != nil || !reflect.DeepEqual(change.Members, []GroupMember{member("b", 55)}) {
		t.Fatalf("want only member b: %+v", change)
	}
}

func TestGroupsDeltaSelectionSendsHeadOnly(t *testing.T) {
	prev := []Group{{Name: "pool", Type: "select", Now: "a", All: []GroupMember{member("a", 10), member("b", 20)}}}
	next := []Group{{Name: "pool", Type: "select", Now: "b", All: prev[0].All}}
	delta := roundTrip(t, prev, next)
	if change := delta.Changes[0]; change.Head == nil || change.Head.Now != "b" || change.All != nil || change.Members != nil {
		t.Fatalf("want head only: %+v", change)
	}
}

func TestGroupsDeltaReordersAddsAndDropsGroups(t *testing.T) {
	prev := []Group{
		{Name: "a", Type: "select", All: []GroupMember{member("x", 1)}},
		{Name: "b", Type: "url-test", All: []GroupMember{member("y", 2)}},
		{Name: "gone", Type: "select", All: []GroupMember{member("z", 3)}},
	}
	next := []Group{
		{Name: "b", Type: "url-test", All: []GroupMember{member("y", 2)}},
		{Name: "new", Type: "select", Now: "x", All: []GroupMember{}},
		{Name: "a", Type: "select", All: []GroupMember{member("x", 1), member("w", 0)}},
	}
	delta := roundTrip(t, prev, next)
	if !reflect.DeepEqual(delta.Order, []string{"b", "new", "a"}) {
		t.Fatalf("order: %v", delta.Order)
	}
}

func TestGroupsDeltaEmptyWhenNothingChanged(t *testing.T) {
	list := []Group{{Name: "pool", Type: "select", Now: "a", All: []GroupMember{member("a", 10)}}}
	if changes, order := Diff(list, list); changes != nil || order != nil {
		t.Fatalf("want nothing: %+v %v", changes, order)
	}
}

func BenchmarkDiffTenThousandOneChange(b *testing.B) {
	all := make([]GroupMember, 10388)
	for i := range all {
		all[i] = member(fmt.Sprintf("node-%05d", i), 50)
	}
	prev := []Group{{Name: "pool", Type: "select", All: all}}
	changed := append([]GroupMember{}, all...)
	changed[5000].Delay = 99
	next := []Group{{Name: "pool", Type: "select", All: changed}}
	b.ResetTimer()
	for range b.N {
		Diff(prev, next)
	}
}

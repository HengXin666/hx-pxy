package proxygroup

import (
	"slices"
	"testing"
)

func TestNodeReferencesListsExplicitNodeIDs(t *testing.T) {
	harness := newSingleNodeHarness(t, 3)
	group, err := harness.service.Create(harness.ctx, CreateRequest{
		Name: "pinned-pair", Strategy: "manual", SourceSpec: SourceSpec{NodeIDs: harness.nodes[:2]},
	})
	if err != nil {
		t.Fatal(err)
	}
	references, err := harness.service.NodeReferences(harness.ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range harness.nodes[:2] {
		if !slices.Equal(references[id], []string{group.ID}) {
			t.Fatalf("references[%s] = %v, want %s", id, references[id], group.ID)
		}
	}
	if len(references[harness.nodes[2]]) != 0 {
		t.Fatalf("unreferenced node listed: %v", references[harness.nodes[2]])
	}
}

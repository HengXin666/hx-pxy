package mihomo

import (
	"bytes"
	"context"
	"slices"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/store"
)

// stickyFixture compiles one group repeatedly with the same Compiler and,
// like the Manager after a successful apply, hands each document's order back.
type stickyFixture struct {
	repository *chainRepository
	compiler   *Compiler
}

func newStickyFixture(t *testing.T, strategy, spec string, nodes ...store.NodeConfigRecord) stickyFixture {
	t.Helper()
	repository := &chainRepository{
		groups: []store.ProxyGroupRecord{{
			ID: "dc", Name: "nm-datacenter", Strategy: strategy, Enabled: true, EmptyBehavior: "fail-closed", SourceSpecJSON: spec,
		}},
		nodes: nodes,
	}
	compiler, err := NewCompiler(repository, plaintextCipher{})
	if err != nil {
		t.Fatal(err)
	}
	return stickyFixture{repository: repository, compiler: compiler}
}

// apply compiles with the given node id -> latency candidates and remembers
// the result as applied.
func (f stickyFixture) apply(t *testing.T, latencies map[string]int) ([]byte, []string) {
	t.Helper()
	f.repository.candidates = nil
	for _, node := range f.repository.nodes {
		if latency, ok := latencies[node.ID]; ok {
			f.repository.candidates = append(f.repository.candidates, latencyCandidate(node.ID, node.Fingerprint, latency))
		}
	}
	compiled, err := f.compiler.Compile(context.Background())
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	f.compiler.rememberAppliedOrder(compiled)
	return compiled.YAML, chainMemberNames(t, decodeDocument(t, compiled.YAML), "nm-datacenter")
}

func stickyNodes(t *testing.T) []store.NodeConfigRecord {
	return []store.NodeConfigRecord{
		chainNodeRecord(t, "node-a", "aaaaaaaaaaaaaaaa0000"),
		chainNodeRecord(t, "node-b", "bbbbbbbbbbbbbbbb0000"),
		chainNodeRecord(t, "node-c", "cccccccccccccccc0000"),
		chainNodeRecord(t, "node-d", "dddddddddddddddd0000"),
	}
}

func names(nodes []store.NodeConfigRecord, indexes ...int) []string {
	result := make([]string, 0, len(indexes))
	for _, index := range indexes {
		result = append(result, nodeProxyName(nodes[index].Fingerprint))
	}
	return result
}

func TestSelectGroupOrderIsStickyUnderJitter(t *testing.T) {
	nodes := stickyNodes(t)[:3]
	fixture := newStickyFixture(t, "manual", latencySortedSpec, nodes...)
	first, members := fixture.apply(t, map[string]int{"node-a": 100, "node-b": 200, "node-c": 300})
	if want := names(nodes, 0, 1, 2); !slices.Equal(members, want) {
		t.Fatalf("first compile members = %v, want latency order %v", members, want)
	}
	// b is now 20 ms faster than a and c overtook nothing that matters: jitter.
	second, _ := fixture.apply(t, map[string]int{"node-a": 130, "node-b": 110, "node-c": 290})
	if !bytes.Equal(first, second) {
		t.Fatalf("latency jitter changed the document:\n%s\n---\n%s", first, second)
	}
}

func TestSelectGroupReordersOnClearImprovement(t *testing.T) {
	nodes := stickyNodes(t)[:3]
	fixture := newStickyFixture(t, "manual", latencySortedSpec, nodes...)
	fixture.apply(t, map[string]int{"node-a": 100, "node-b": 200, "node-c": 300})
	// c beats a by 80 ms (80%): more than 50 ms and 30%, so latency order wins.
	_, members := fixture.apply(t, map[string]int{"node-a": 100, "node-b": 200, "node-c": 20})
	if want := names(nodes, 2, 0, 1); !slices.Equal(members, want) {
		t.Fatalf("members = %v, want %v", members, want)
	}
	// c fell back to 150 ms: a is now fastest but only 50 ms (not more) better, so the order sticks.
	_, members = fixture.apply(t, map[string]int{"node-a": 100, "node-b": 200, "node-c": 150})
	if want := names(nodes, 2, 0, 1); !slices.Equal(members, want) {
		t.Fatalf("members after small change = %v, want %v", members, want)
	}
}

func TestSelectGroupStickyOrderHandlesRemovedAndNewMembers(t *testing.T) {
	nodes := stickyNodes(t)
	fixture := newStickyFixture(t, "manual", latencySortedSpec, nodes...)
	fixture.apply(t, map[string]int{"node-a": 100, "node-b": 200, "node-c": 300})
	// b left the pool; d joined faster than everyone but not clearly faster
	// than a (10 ms), so it is appended after the kept members.
	_, members := fixture.apply(t, map[string]int{"node-a": 100, "node-c": 300, "node-d": 90})
	if want := names(nodes, 0, 2, 3); !slices.Equal(members, want) {
		t.Fatalf("members = %v, want %v", members, want)
	}
	// The first member leaving promotes the next kept member, not latency.
	_, members = fixture.apply(t, map[string]int{"node-c": 300, "node-d": 280})
	if want := names(nodes, 2, 3); !slices.Equal(members, want) {
		t.Fatalf("members after first left = %v, want %v", members, want)
	}
}

func TestSelectGroupStickyOrderUsesRetainMargin(t *testing.T) {
	nodes := stickyNodes(t)[:2]
	spec := `{"node_ids":[],"subscription_ids":["sub"],"sort_by":"latency","retain":{"margin":10},"interval_seconds":300}`
	fixture := newStickyFixture(t, "manual", spec, nodes...)
	fixture.apply(t, map[string]int{"node-a": 100, "node-b": 200})
	// 15 ms is under the default margin but over the group's retain margin.
	_, members := fixture.apply(t, map[string]int{"node-a": 100, "node-b": 85})
	if want := names(nodes, 1, 0); !slices.Equal(members, want) {
		t.Fatalf("members = %v, want %v", members, want)
	}
}

func TestFallbackGroupKeepsExactLatencyOrder(t *testing.T) {
	nodes := stickyNodes(t)[:3]
	fixture := newStickyFixture(t, "fallback", latencySortedSpec, nodes...)
	fixture.apply(t, map[string]int{"node-a": 100, "node-b": 200, "node-c": 300})
	_, members := fixture.apply(t, map[string]int{"node-a": 130, "node-b": 110, "node-c": 290})
	if want := names(nodes, 1, 0, 2); !slices.Equal(members, want) {
		t.Fatalf("fallback members = %v, want exact latency order %v", members, want)
	}
}

func TestSelectGroupPinnedNodesStayFirst(t *testing.T) {
	nodes := stickyNodes(t)[:3]
	spec := `{"node_ids":["node-c"],"subscription_ids":["sub"],"sort_by":"latency","interval_seconds":300}`
	fixture := newStickyFixture(t, "manual", spec, nodes...)
	fixture.apply(t, map[string]int{"node-a": 100, "node-b": 200, "node-c": 300})
	_, members := fixture.apply(t, map[string]int{"node-a": 300, "node-b": 10, "node-c": 300})
	if want := names(nodes, 2, 1, 0); !slices.Equal(members, want) {
		t.Fatalf("members = %v, want pinned first then latency order %v", members, want)
	}
}

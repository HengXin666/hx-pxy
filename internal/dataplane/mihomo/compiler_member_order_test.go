package mihomo

import (
	"bytes"
	"context"
	"slices"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/store"
)

// memberOrderFixture is three latency-sorted nodes behind one subscription,
// in a group with the given strategy and source spec.
type memberOrderFixture struct {
	nodes []store.NodeConfigRecord
	spec  string
}

func newMemberOrderFixture(t *testing.T, spec string) memberOrderFixture {
	return memberOrderFixture{
		nodes: []store.NodeConfigRecord{
			chainNodeRecord(t, "node-a", "aaaaaaaaaaaaaaaa0000"),
			chainNodeRecord(t, "node-b", "bbbbbbbbbbbbbbbb0000"),
			chainNodeRecord(t, "node-c", "cccccccccccccccc0000"),
		},
		spec: spec,
	}
}

// compile compiles the group with each node's latency as given, in node order.
func (f memberOrderFixture) compile(t *testing.T, strategy string, latencies ...int) ([]byte, []string) {
	t.Helper()
	candidates := make([]store.GroupNodeCandidate, 0, len(f.nodes))
	for index, node := range f.nodes {
		candidates = append(candidates, latencyCandidate(node.ID, node.Fingerprint, latencies[index]))
	}
	repository := chainRepository{
		groups: []store.ProxyGroupRecord{{
			ID: "dc", Name: "nm-datacenter", Strategy: strategy, Enabled: true, EmptyBehavior: "fail-closed",
			SourceSpecJSON: f.spec,
		}},
		nodes:      f.nodes,
		candidates: candidates,
	}
	compiler, err := NewCompiler(repository, plaintextCipher{})
	if err != nil {
		t.Fatal(err)
	}
	compiled, err := compiler.Compile(context.Background())
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	return compiled.YAML, chainMemberNames(t, decodeDocument(t, compiled.YAML), "nm-datacenter")
}

func (f memberOrderFixture) name(index int) string {
	return nodeProxyName(f.nodes[index].Fingerprint)
}

const latencySortedSpec = `{"node_ids":[],"subscription_ids":["sub"],"sort_by":"latency","interval_seconds":300}`

func TestUnorderedGroupsKeepStableBytesWhenLatenciesSwap(t *testing.T) {
	fixture := newMemberOrderFixture(t, latencySortedSpec)
	for _, strategy := range []string{"url-test", "round-robin", "consistent-hashing", "sticky-sessions"} {
		first, members := fixture.compile(t, strategy, 100, 200, 300)
		second, _ := fixture.compile(t, strategy, 300, 200, 100)
		if !bytes.Equal(first, second) {
			t.Fatalf("%s: a latency change alone changed the document:\n%s\n---\n%s", strategy, first, second)
		}
		if !slices.IsSorted(members) || len(members) != 3 {
			t.Fatalf("%s: members are not in stable order: %v", strategy, members)
		}
	}
}

func TestPriorityGroupsFollowLatencyOrder(t *testing.T) {
	fixture := newMemberOrderFixture(t, latencySortedSpec)
	for _, strategy := range []string{"fallback", "manual"} {
		_, fast := fixture.compile(t, strategy, 100, 200, 300)
		if want := []string{fixture.name(0), fixture.name(1), fixture.name(2)}; !slices.Equal(fast, want) {
			t.Fatalf("%s: members = %v, want %v", strategy, fast, want)
		}
		_, swapped := fixture.compile(t, strategy, 300, 200, 100)
		if want := []string{fixture.name(2), fixture.name(1), fixture.name(0)}; !slices.Equal(swapped, want) {
			t.Fatalf("%s: members after swap = %v, want %v", strategy, swapped, want)
		}
	}
}

func TestLimitStillKeepsFastestMembersOfUnorderedGroup(t *testing.T) {
	fixture := newMemberOrderFixture(t, `{"node_ids":[],"subscription_ids":["sub"],"sort_by":"latency","limit":2,"interval_seconds":300}`)
	// c is fastest, then a; the emitted list is the two fastest in name order.
	_, members := fixture.compile(t, "url-test", 150, 300, 100)
	if want := []string{fixture.name(0), fixture.name(2)}; !slices.Equal(members, want) {
		t.Fatalf("members = %v, want %v", members, want)
	}
}

func TestUnorderedGroupKeepsGroupReferencesFirstAndDirectLast(t *testing.T) {
	fixture := newMemberOrderFixture(t, `{"node_ids":[],"group_ids":["dc-ref"],"subscription_ids":["sub"],"sort_by":"latency","include_direct":true,"interval_seconds":300}`)
	repository := chainRepository{
		groups: []store.ProxyGroupRecord{
			{ID: "dc-ref", Name: "zz-ref", Strategy: "manual", Enabled: true, EmptyBehavior: "direct", SourceSpecJSON: `{"node_ids":[]}`},
			{ID: "dc", Name: "nm-datacenter", Strategy: "url-test", Enabled: true, EmptyBehavior: "fail-closed", SourceSpecJSON: fixture.spec},
		},
		nodes: fixture.nodes,
		candidates: []store.GroupNodeCandidate{
			latencyCandidate("node-a", fixture.nodes[0].Fingerprint, 300),
			latencyCandidate("node-b", fixture.nodes[1].Fingerprint, 200),
			latencyCandidate("node-c", fixture.nodes[2].Fingerprint, 100),
		},
	}
	compiler, err := NewCompiler(repository, plaintextCipher{})
	if err != nil {
		t.Fatal(err)
	}
	compiled, err := compiler.Compile(context.Background())
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	members := chainMemberNames(t, decodeDocument(t, compiled.YAML), "nm-datacenter")
	want := []string{"zz-ref", fixture.name(0), fixture.name(1), fixture.name(2), "DIRECT"}
	if !slices.Equal(members, want) {
		t.Fatalf("members = %v, want %v", members, want)
	}
}

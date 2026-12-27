package mihomo

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/store"
)

// compileLargePool compiles one group over 250 subscription nodes whose
// latency grows with their index, so node 0 is the fastest
func compileLargePool(t *testing.T, strategy, spec string) []string {
	t.Helper()
	nodes := make([]store.NodeConfigRecord, 0, 250)
	candidates := make([]store.GroupNodeCandidate, 0, 250)
	for index := 0; index < 250; index++ {
		id := fmt.Sprintf("node-%03d", index)
		fingerprint := fmt.Sprintf("%016x0000", index+1)
		nodes = append(nodes, chainNodeRecord(t, id, fingerprint))
		candidates = append(candidates, latencyCandidate(id, fingerprint, 100+index))
	}
	repository := chainRepository{
		groups: []store.ProxyGroupRecord{{
			ID: "pool", Name: "big-pool", Strategy: strategy, Enabled: true, EmptyBehavior: "fail-closed",
			SourceSpecJSON: spec,
		}},
		nodes:      nodes,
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
	if compiled.ProxyCount < 250 {
		t.Fatalf("document carries %d proxies, want every node (250) still probe-able", compiled.ProxyCount)
	}
	return chainMemberNames(t, decodeDocument(t, compiled.YAML), "big-pool")
}

func TestMihomoTestedGroupsCarryAtMostTheCapOfFastestNodes(t *testing.T) {
	spec := `{"node_ids":[],"subscription_ids":["sub"],"interval_seconds":300}`
	for _, strategy := range []string{"url-test", "fallback", "round-robin", "consistent-hashing", "sticky-sessions"} {
		members := compileLargePool(t, strategy, spec)
		if len(members) != autoTestedMemberCap {
			t.Fatalf("%s: %d members, want %d", strategy, len(members), autoTestedMemberCap)
		}
		if !slices.Contains(members, nodeProxyName(fmt.Sprintf("%016x0000", 1))) ||
			slices.Contains(members, nodeProxyName(fmt.Sprintf("%016x0000", 250))) {
			t.Fatalf("%s: the cap did not keep the fastest nodes", strategy)
		}
	}
}

func TestCapLeavesSelectGroupsAndExplicitLimitsAlone(t *testing.T) {
	if members := compileLargePool(t, "manual", `{"node_ids":[],"subscription_ids":["sub"]}`); len(members) != 250 {
		t.Fatalf("select group: %d members, want all 250 (Mihomo does not test a select group)", len(members))
	}
	limited := `{"node_ids":[],"subscription_ids":["sub"],"limit":230,"interval_seconds":300}`
	if members := compileLargePool(t, "url-test", limited); len(members) != 230 {
		t.Fatalf("explicit limit: %d members, want 230", len(members))
	}
}

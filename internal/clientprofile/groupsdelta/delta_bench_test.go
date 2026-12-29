package groupsdelta_test

import (
	"testing"

	"github.com/HengXin666/hx-pxy/internal/benchfixture"
	"github.com/HengXin666/hx-pxy/internal/clientprofile/groupsdelta"
)

// Issue #159: 6739 nodes in 17 groups; from one version to the next the
// moved delay passes to the next node, so two nodes change.
func BenchmarkDiff7kNodes17GroupsOneDelay(b *testing.B) {
	prev, next := benchfixture.GroupList(1), benchfixture.GroupList(2)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if changes, _ := groupsdelta.Diff(prev, next); len(changes) != 5 {
			b.Fatalf("changes = %d, want both nodes in 节点选择, 自动选择, GLOBAL and their regions", len(changes))
		}
	}
}

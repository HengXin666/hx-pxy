package mihomo

import (
	"context"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/listener"
	"github.com/HengXin666/hx-pxy/internal/metrics"
	"github.com/HengXin666/hx-pxy/internal/store"
)

// A connection on the shared port is credited to the member its username
// selects and to the carrier row, so the 中转 page can tell which service is
// still used; another member on the same port gets nothing.
func TestSharedInboundConnectionsCreditTheMemberListener(t *testing.T) {
	repository := sharedInboundRepository{
		groups: []store.ProxyGroupRecord{testGroup("group-a"), testGroup("group-b")},
		listeners: []store.ListenerRecord{
			aggregateListener("agg-standard", "mixed", listener.SharedInboundStandardOwner, 7890),
			memberListener(t, "member-a", "service-a", "mixed", "group-a", "alice", "pass-a", listener.SharedInboundStandardOwner, 7890),
			memberListener(t, "member-b", "service-b", "http", "group-b", "bob", "pass-b", listener.SharedInboundStandardOwner, 7890),
		},
	}
	compiler, err := NewCompiler(repository, plaintextCipher{})
	if err != nil {
		t.Fatal(err)
	}
	compiled, err := compiler.Compile(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(compiled.SharedMembers) != 2 {
		t.Fatalf("shared members = %+v, want two", compiled.SharedMembers)
	}
	identities := map[string][]metrics.Resource{}
	addSharedMemberIdentities(identities, compiled.SharedMembers)
	inbound := SharedListenerConfigName(listener.SharedInboundStandardOwner, "mixed")
	snapshot := mapTrafficConnections([]runtimeConnection{
		{ID: "c1", Upload: 1, Download: 2, Metadata: connectionMetadata{InboundName: inbound, InboundUser: "bob"}},
		{ID: "c2", Upload: 1, Download: 2, Metadata: connectionMetadata{InboundName: inbound, InboundUser: "mallory"}},
	}, identities)
	got := map[string][]string{}
	for _, connection := range snapshot.Connections {
		for _, resource := range connection.Resources {
			got[connection.ID] = append(got[connection.ID], resource.ID)
		}
	}
	if len(got["c1"]) != 2 || got["c1"][0] != "agg-standard" || got["c1"][1] != "member-b" {
		t.Fatalf("bob's connection credited %v, want carrier then member-b", got["c1"])
	}
	if len(got["c2"]) != 1 || got["c2"][0] != "agg-standard" {
		t.Fatalf("an unknown username credited %v, want only the carrier", got["c2"])
	}
}

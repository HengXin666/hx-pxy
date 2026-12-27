package mihomo

import (
	"context"
	"testing"
	"time"

	"github.com/HengXin666/hx-pxy/internal/store"
)

type countingIdentityRepository struct {
	Repository
	nodeReads int
	nodes     []store.NodeConfigRecord
}

func (r *countingIdentityRepository) ListNodeConfigs(context.Context, []string) ([]store.NodeConfigRecord, error) {
	r.nodeReads++
	return r.nodes, nil
}

func (r *countingIdentityRepository) ListProxyGroups(context.Context) ([]store.ProxyGroupRecord, error) {
	return []store.ProxyGroupRecord{{ID: "group-a", Name: "pool"}}, nil
}

func (r *countingIdentityRepository) ListResidentialChannels(context.Context) ([]store.ResidentialChannelRecord, error) {
	return nil, nil
}

func TestTrafficIdentitiesReadNodesOncePerAcceptedDocument(t *testing.T) {
	repository := &countingIdentityRepository{nodes: []store.NodeConfigRecord{{ID: "node-1", Fingerprint: "abc"}}}
	manager := &Manager{compiler: &Compiler{repository: repository}}
	appliedAt := time.Now().UTC()
	view := &runtimeView{status: Status{LastApplyAt: &appliedAt}, endpoints: []Endpoint{{ID: "listener-1"}}}

	for poll := 0; poll < 30; poll++ {
		identities, err := manager.trafficIdentities(context.Background(), view)
		if err != nil {
			t.Fatal(err)
		}
		if got := identities[nodeProxyName("abc")]; len(got) != 1 || got[0].ID != "node-1" {
			t.Fatalf("node identity = %+v", got)
		}
	}
	if repository.nodeReads != 1 {
		t.Fatalf("30 polls of one document read the node table %d times, want 1", repository.nodeReads)
	}

	repository.nodes = append(repository.nodes, store.NodeConfigRecord{ID: "node-2", Fingerprint: "def"})
	reapplied := appliedAt.Add(time.Second)
	next := &runtimeView{status: Status{LastApplyAt: &reapplied}, endpoints: []Endpoint{{ID: "listener-1"}}}
	identities, err := manager.trafficIdentities(context.Background(), next)
	if err != nil {
		t.Fatal(err)
	}
	if repository.nodeReads != 2 || len(identities[nodeProxyName("def")]) != 1 {
		t.Fatalf("after an apply: reads=%d, new node labelled=%v", repository.nodeReads, identities[nodeProxyName("def")])
	}
	if got := identities[listenerConfigName("listener-1")]; len(got) != 1 || got[0].Type != store.TrafficResourceListener {
		t.Fatalf("listener identity = %+v", got)
	}

	manager.identities.builtAt = time.Now().Add(-trafficIdentityMaxAge)
	if _, err := manager.trafficIdentities(context.Background(), next); err != nil {
		t.Fatal(err)
	}
	if repository.nodeReads != 3 {
		t.Fatalf("an old map was served again: reads=%d, want 3", repository.nodeReads)
	}
}

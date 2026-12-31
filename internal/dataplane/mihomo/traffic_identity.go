package mihomo

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/HengXin666/hx-pxy/internal/metrics"
	"github.com/HengXin666/hx-pxy/internal/store"
)

// trafficIdentityMaxAge bounds how long one identity map serves the
// per-second traffic poll when no apply happened in between, so a database
// edit that never reached an apply (a renamed group row) still shows up
const trafficIdentityMaxAge = time.Minute

// trafficIdentityCache is the proxy/group/listener name -> resource map the
// traffic poll labels connections with. Building it reads every node row, so
// it is rebuilt only when the accepted document changes or it gets old
type trafficIdentityCache struct {
	mu      sync.Mutex
	key     trafficIdentityKey
	builtAt time.Time
	byName  map[string][]metrics.Resource
}

// trafficIdentityKey names the accepted document: a new apply moves
// LastApplyAt, and the endpoint slice is replaced, never edited in place
type trafficIdentityKey struct {
	appliedAt time.Time
	endpoints int
	first     *Endpoint
}

func identityKeyOf(view *runtimeView) trafficIdentityKey {
	key := trafficIdentityKey{endpoints: len(view.endpoints)}
	if view.status.LastApplyAt != nil {
		key.appliedAt = *view.status.LastApplyAt
	}
	if len(view.endpoints) > 0 {
		key.first = &view.endpoints[0]
	}
	return key
}

/*
流量统计的名称到资源映射按已接受的配置缓存, 不再每秒重读全部节点行
.agents/notes/implemented/bug-fix/2026-12-28-traffic-identity-cache.md
*/
func (m *Manager) trafficIdentities(ctx context.Context, view *runtimeView) (map[string][]metrics.Resource, error) {
	cache := &m.identities
	cache.mu.Lock()
	defer cache.mu.Unlock()
	key := identityKeyOf(view)
	now := time.Now()
	if cache.byName != nil && cache.key == key && now.Sub(cache.builtAt) < trafficIdentityMaxAge {
		return cache.byName, nil
	}
	byName, err := m.buildTrafficIdentities(ctx, view.endpoints, view.sharedMembers)
	if err != nil {
		return nil, err
	}
	cache.key, cache.builtAt, cache.byName = key, now, byName
	return byName, nil
}

func (m *Manager) buildTrafficIdentities(ctx context.Context, endpoints []Endpoint, members []SharedMember) (map[string][]metrics.Resource, error) {
	nodes, err := m.compiler.repository.ListNodeConfigs(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("list traffic node identities: %w", err)
	}
	groups, err := m.compiler.repository.ListProxyGroups(ctx)
	if err != nil {
		return nil, fmt.Errorf("list traffic group identities: %w", err)
	}
	channels, err := m.compiler.repository.ListResidentialChannels(ctx)
	if err != nil {
		return nil, fmt.Errorf("list residential traffic identities: %w", err)
	}
	identities := make(map[string][]metrics.Resource, len(nodes)+len(groups)+len(endpoints))
	for _, record := range nodes {
		addTrafficIdentity(identities, nodeProxyName(record.Fingerprint), metrics.Resource{Type: store.TrafficResourceNode, ID: record.ID})
	}
	for _, record := range groups {
		addTrafficIdentity(identities, record.Name, metrics.Resource{Type: store.TrafficResourceProxyGroup, ID: record.ID})
	}
	for _, endpoint := range endpoints {
		addTrafficIdentity(identities, listenerConfigName(endpoint.ID), metrics.Resource{Type: store.TrafficResourceListener, ID: endpoint.ID})
	}
	addSharedMemberIdentities(identities, members)
	for _, channel := range channels {
		resource := metrics.Resource{Type: store.TrafficResourceResidentialChannel, ID: channel.ID}
		addTrafficIdentity(identities, listenerConfigName(channel.ListenerID), resource)
		if channel.DirectListenerID != "" {
			addTrafficIdentity(identities, listenerConfigName(channel.DirectListenerID), resource)
		}
	}
	return identities, nil
}

// sharedMemberKey names one member of a shared inbound in the identity map:
// the carrier's inbound name and the username Mihomo reports as inboundUser.
// The NUL cannot occur in either, so it never collides with a proxy name.
func sharedMemberKey(inbound, username string) string { return inbound + "\x00" + username }

// addSharedMemberIdentities credits a shared-inbound connection to both the
// carrier row (the shared port) and the member listener its username selects.
/*
共享入口的连接按 (入口名, 用户名) 同时记到聚合行和成员监听器
.agents/notes/implemented/feature/2027-01-01-listener-used-by.md
*/
func addSharedMemberIdentities(identities map[string][]metrics.Resource, members []SharedMember) {
	carriers := map[string]bool{}
	for _, member := range members {
		if !carriers[member.Inbound] && member.CarrierID != "" {
			carriers[member.Inbound] = true
			addTrafficIdentity(identities, member.Inbound, metrics.Resource{Type: store.TrafficResourceListener, ID: member.CarrierID})
		}
		addTrafficIdentity(identities, sharedMemberKey(member.Inbound, member.Username),
			metrics.Resource{Type: store.TrafficResourceListener, ID: member.ListenerID})
	}
}

func addTrafficIdentity(identities map[string][]metrics.Resource, name string, resource metrics.Resource) {
	identities[name] = append(identities[name], resource)
}

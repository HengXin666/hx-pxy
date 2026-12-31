package clientprofile

import (
	"context"
	"net/netip"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/HengXin666/hx-pxy/internal/clientprofile/procunit"
	"github.com/HengXin666/hx-pxy/internal/clientprofile/usage"
)

// trafficReuse is how long one connections snapshot serves every caller;
// with it, any number of open streams cost one controller call per second.
const trafficReuse = 900 * time.Millisecond

// Rate is up/down in bytes per second.
type Rate struct {
	Up   int64 `json:"up"`
	Down int64 `json:"down"`
}

// Traffic is one `traffic` event: the total rate from the controller's
// totals, and the split by where the live connections' bytes went
// (CLIENT_API §3.4.1): direct (the final hop is DIRECT), reject (REJECT*)
// and proxy (any node). The split is per connection, so bytes of a
// connection that opened and closed between two samples are in the total
// but in no class.
type Traffic struct {
	Up     int64          `json:"up"`
	Down   int64          `json:"down"`
	Direct Rate           `json:"direct"`
	Proxy  Rate           `json:"proxy"`
	Reject Rate           `json:"reject"`
	Top    []TrafficEntry `json:"top"`
}

// TrafficEntry is one outbound in the top list: the node (or DIRECT /
// REJECT) the bytes left through and the group the rule picked.
type TrafficEntry struct {
	Node  string `json:"node"`
	Group string `json:"group"`
	Class string `json:"class"`
	Up    int64  `json:"up"`
	Down  int64  `json:"down"`
}

// Traffic classes of a connection (ConnectionClass).
const (
	ClassDirect = "direct"
	ClassProxy  = "proxy"
	ClassReject = "reject"
)

// trafficTop bounds the top list.
const trafficTop = 5

// ConnectionClass classifies a connection by its final hop. Mihomo lists
// chains outermost-last: chains[0] is the outbound that carried the bytes,
// the last element the group the rule matched.
/*
流量按最终出口拆成 直连 / 代理 / 拒绝, 由守护进程从连接快照算
.agents/notes/implemented/feature/2026-12-19-client-traffic-split.md
*/
func ConnectionClass(chains []string) string {
	if len(chains) == 0 {
		return ClassDirect
	}
	hop := strings.ToUpper(strings.TrimSpace(chains[0]))
	switch {
	case hop == "DIRECT":
		return ClassDirect
	case strings.HasPrefix(hop, "REJECT"):
		return ClassReject
	}
	return ClassProxy
}

// splitTraffic sums the per-connection speeds by class and by outbound.
func splitTraffic(rate Traffic, items []Connection) Traffic {
	rate.Top = []TrafficEntry{}
	byNode := map[string]*TrafficEntry{}
	for index := range items {
		item := &items[index]
		if item.UpSpeed == 0 && item.DownSpeed == 0 {
			continue
		}
		class := ConnectionClass(item.Chains)
		target := &rate.Proxy
		switch class {
		case ClassDirect:
			target = &rate.Direct
		case ClassReject:
			target = &rate.Reject
		}
		target.Up += item.UpSpeed
		target.Down += item.DownSpeed
		node, group := "DIRECT", ""
		if len(item.Chains) > 0 {
			node, group = item.Chains[0], item.Chains[len(item.Chains)-1]
		}
		key := node + "\x00" + group
		entry := byNode[key]
		if entry == nil {
			entry = &TrafficEntry{Node: node, Group: group, Class: class}
			byNode[key] = entry
		}
		entry.Up += item.UpSpeed
		entry.Down += item.DownSpeed
	}
	for _, entry := range byNode {
		rate.Top = append(rate.Top, *entry)
	}
	sort.Slice(rate.Top, func(a, b int) bool {
		left, right := rate.Top[a], rate.Top[b]
		if left.Up+left.Down != right.Up+right.Down {
			return left.Up+left.Down > right.Up+right.Down
		}
		return left.Node+left.Group < right.Node+right.Group
	})
	if len(rate.Top) > trafficTop {
		rate.Top = rate.Top[:trafficTop]
	}
	return rate
}

type connectionTotals struct{ upload, download int64 }

// trafficCache derives speeds from two consecutive controller snapshots.
type trafficCache struct {
	mu       sync.Mutex
	at       time.Time
	snapshot ConnectionsSnapshot
	rate     Traffic
	previous map[string]connectionTotals
	// owners is who holds each live connection's local socket, looked up once when the connection appears
	owners map[string]usage.Owner
}

// ownerRetry is how long a connection whose owner was not found is asked about again.
const ownerRetry = 8 * time.Second

// OwnerResolver names the processes holding local sockets (procunit.Resolver).
type OwnerResolver interface {
	Owners([]procunit.Socket) map[procunit.Socket]procunit.Owner
}

// Connections is GET /connections with per-connection speeds.
func (s *Service) Connections(ctx context.Context) (ConnectionsSnapshot, error) {
	snapshot, _, err := s.sample(ctx)
	return snapshot, err
}

// Traffic is the current up/down rate.
func (s *Service) Traffic(ctx context.Context) (Traffic, error) {
	_, rate, err := s.sample(ctx)
	return rate, err
}

func (s *Service) sample(ctx context.Context) (ConnectionsSnapshot, Traffic, error) {
	if err := s.requireDataplane(); err != nil {
		return ConnectionsSnapshot{}, Traffic{}, err
	}
	cache := &s.traffic
	cache.mu.Lock()
	defer cache.mu.Unlock()
	now := s.now()
	if !cache.at.IsZero() && now.Sub(cache.at) < trafficReuse {
		return copySnapshot(cache.snapshot), copyTraffic(cache.rate), nil
	}
	fresh, err := s.dataplane.Connections(ctx)
	if err != nil {
		return ConnectionsSnapshot{}, Traffic{}, err
	}
	elapsed := now.Sub(cache.at).Seconds()
	rate := Traffic{}
	if !cache.at.IsZero() && elapsed > 0 {
		rate.Up = perSecond(fresh.UploadTotal-cache.snapshot.UploadTotal, elapsed)
		rate.Down = perSecond(fresh.DownloadTotal-cache.snapshot.DownloadTotal, elapsed)
	}
	totals := make(map[string]connectionTotals, len(fresh.Items))
	owners := s.connectionOwners(cache.owners, fresh.Items)
	flows := make([]usage.Flow, len(fresh.Items))
	for index := range fresh.Items {
		item := &fresh.Items[index]
		before, seen := cache.previous[item.ID]
		if seen && elapsed > 0 {
			item.UpSpeed = perSecond(item.Upload-before.upload, elapsed)
			item.DownSpeed = perSecond(item.Download-before.download, elapsed)
		}
		totals[item.ID] = connectionTotals{upload: item.Upload, download: item.Download}
		flows[index] = usageFlow(item, before, seen, !cache.at.IsZero())
		flows[index].Owner = owners[item.ID]
	}
	if s.usage != nil {
		s.usage.Observe(now, flows, s.apps)
	}
	rate = splitTraffic(rate, fresh.Items)
	cache.at, cache.snapshot, cache.rate, cache.previous, cache.owners = now, fresh, rate, totals, owners
	return copySnapshot(fresh), copyTraffic(rate), nil
}

// connectionOwners keeps the owners of connections already seen and asks /proc once for the new ones.
/*
新连接按来源端口查一次持有进程和它的 systemd unit, 之后跟着连接走
.agents/notes/implemented/feature/2027-01-01-listener-used-by.md
*/
func (s *Service) connectionOwners(previous map[string]usage.Owner, items []Connection) map[string]usage.Owner {
	out := make(map[string]usage.Owner, len(items))
	if s.owners == nil {
		return out
	}
	ask := map[procunit.Socket][]string{}
	sockets := []procunit.Socket{}
	for index := range items {
		item := &items[index]
		// a miss is retried while the connection is young: the resolver walks /proc/*/fd at most every 5 s
		if owner, known := previous[item.ID]; known && (owner.PID != 0 || s.now().Sub(item.Start) > ownerRetry) {
			out[item.ID] = owner
			continue
		}
		source, err := netip.ParseAddrPort(item.Source)
		if err != nil {
			continue
		}
		network := strings.ToLower(item.Network)
		if network != "tcp" && network != "udp" {
			continue
		}
		socket := procunit.Socket{Network: network, Source: source}
		if ask[socket] == nil {
			sockets = append(sockets, socket)
		}
		ask[socket] = append(ask[socket], item.ID)
		out[item.ID] = usage.Owner{}
	}
	for socket, owner := range s.owners.Owners(sockets) {
		for _, id := range ask[socket] {
			out[id] = usage.Owner{PID: owner.PID, Process: owner.Process, Unit: owner.Unit, Raw: owner.Raw,
				Service: owner.Service, Desktop: owner.Desktop, Container: owner.Container}
		}
	}
	return out
}

// usageFlow is a connection as the usage ledger reads it. A connection that opened since the previous sample
// brings all its bytes; on the first sample nothing is new.
func usageFlow(item *Connection, before connectionTotals, seen, counted bool) usage.Flow {
	flow := usage.Flow{
		ID: item.ID, Process: item.Process, ProcessPath: item.ProcessPath, Inbound: item.Inbound,
		InboundType: item.InboundType, InboundUser: item.InboundUser, Source: item.Source, Rule: item.Rule,
		RulePayload: item.RulePayload, Host: item.Host, Chains: item.Chains, UpRate: item.UpSpeed, DownRate: item.DownSpeed,
	}
	switch {
	case seen:
		flow.UpDelta, flow.DownDelta = item.Upload-before.upload, item.Download-before.download
	case counted:
		flow.UpDelta, flow.DownDelta = item.Upload, item.Download
	}
	return flow
}

func copyTraffic(rate Traffic) Traffic {
	rate.Top = append([]TrafficEntry{}, rate.Top...)
	return rate
}

func perSecond(delta int64, seconds float64) int64 {
	if delta <= 0 {
		return 0
	}
	return int64(float64(delta) / seconds)
}

func copySnapshot(snapshot ConnectionsSnapshot) ConnectionsSnapshot {
	snapshot.Items = append([]Connection{}, snapshot.Items...)
	return snapshot
}

package usage

import (
	"sync"
	"time"
)

const (
	minuteSlots = 60
	hourSlots   = 24
	// MaxKeys bounds each dimension of one bucket; the rest is counted under Other.
	MaxKeys = 128
	// Other collects the keys past MaxKeys in a bucket.
	Other       = "~other"
	maxIdents   = 1024
	maxChains   = 3
	identMaxAge = 25 * time.Hour
)

// Counter is bytes up and down.
type Counter struct {
	Up   int64 `json:"up"`
	Down int64 `json:"down"`
}

func (c *Counter) add(up, down int64) { c.Up += up; c.Down += down }

// dim is one bucket dimension.
type dim int

const (
	dimConsumer dim = iota
	dimGroup
	dimNode
	// dimNodeUser and dimGroupUser key a pair (pairKey): who went through a node or a group in the window.
	dimNodeUser
	dimGroupUser
	dimCount
)

// pairKey joins a node or group with a consumer key for the pair dimensions.
func pairKey(name, consumer string) string { return name + "\x00" + consumer }

type bucket struct {
	start time.Time
	total Counter
	dims  [dimCount]map[string]*Counter
}

func (b *bucket) reset(start time.Time) {
	b.start, b.total = start, Counter{}
	for index := range b.dims {
		b.dims[index] = map[string]*Counter{}
	}
}

func (b *bucket) add(d dim, key string, up, down int64) {
	entry := b.dims[d][key]
	if entry == nil {
		if len(b.dims[d]) >= MaxKeys {
			key = Other
			entry = b.dims[d][key]
		}
		if entry == nil {
			entry = &Counter{}
			b.dims[d][key] = entry
		}
	}
	entry.add(up, down)
}

// live is what the newest sample showed, per key.
type live struct {
	Connections int
	Rate        Counter
	Groups      map[string]bool
	Nodes       map[string]bool
	Consumers   map[string]bool
	Chains      map[string]*chainCount
}

type chainCount struct {
	hops  []string
	rule  string
	count int
}

func newLive() *live {
	return &live{Groups: map[string]bool{}, Nodes: map[string]bool{}, Consumers: map[string]bool{}, Chains: map[string]*chainCount{}}
}

// Ledger keeps the rolling usage: 60 one-minute and 24 one-hour buckets, plus the newest sample by key.
// It holds no goroutine; Observe is called from the traffic sampler, View from a request.
type Ledger struct {
	mu        sync.Mutex
	minutes   [minuteSlots]bucket
	hours     [hourSlots]bucket
	idents    map[string]identSeen
	sampledAt time.Time
	live      [dimCount]map[string]*live
}

type identSeen struct {
	Identity
	at time.Time
}

func NewLedger() *Ledger {
	l := &Ledger{idents: map[string]identSeen{}}
	for index := range l.live {
		l.live[index] = map[string]*live{}
	}
	return l
}

func (l *Ledger) slot(at time.Time, hourly bool) *bucket {
	if hourly {
		start := at.Truncate(time.Hour)
		b := &l.hours[(start.Unix()/3600)%hourSlots]
		if !b.start.Equal(start) {
			b.reset(start)
		}
		return b
	}
	start := at.Truncate(time.Minute)
	b := &l.minutes[(start.Unix()/60)%minuteSlots]
	if !b.start.Equal(start) {
		b.reset(start)
	}
	return b
}

// Observe folds one sample: the delta bytes go to the buckets of `at`, and the sample replaces the live view.
func (l *Ledger) Observe(at time.Time, flows []Flow, apps Apps) {
	l.mu.Lock()
	defer l.mu.Unlock()
	minute, hour := l.slot(at, false), l.slot(at, true)
	for index := range l.live {
		l.live[index] = map[string]*live{}
	}
	l.sampledAt = at
	for index := range flows {
		flow := &flows[index]
		id := Identify(*flow, apps)
		l.remember(id, at)
		hops := Hops(flow.Chains)
		node := hops[len(hops)-1]
		groups := hops[:len(hops)-1]
		up, down := max(flow.UpDelta, 0), max(flow.DownDelta, 0)
		for _, b := range []*bucket{minute, hour} {
			b.total.add(up, down)
			b.add(dimConsumer, id.Key, up, down)
			b.add(dimNode, node, up, down)
			b.add(dimNodeUser, pairKey(node, id.Key), up, down)
			for _, group := range groups {
				b.add(dimGroup, group, up, down)
				b.add(dimGroupUser, pairKey(group, id.Key), up, down)
			}
		}
		consumer := l.liveOf(dimConsumer, id.Key)
		consumer.touch(flow)
		consumer.Nodes[node] = true
		chainKey := flow.Rule + "\x00" + joinHops(hops)
		if chain := consumer.Chains[chainKey]; chain != nil {
			chain.count++
		} else {
			consumer.Chains[chainKey] = &chainCount{hops: hops, rule: ruleText(flow.Rule, flow.RulePayload), count: 1}
		}
		nodeLive := l.liveOf(dimNode, node)
		nodeLive.touch(flow)
		nodeLive.Consumers[id.Key] = true
		for _, group := range groups {
			consumer.Groups[group] = true
			nodeLive.Groups[group] = true
			groupLive := l.liveOf(dimGroup, group)
			groupLive.touch(flow)
			groupLive.Consumers[id.Key] = true
			groupLive.Nodes[node] = true
		}
	}
	l.pruneIdents(at)
}

func (l *Ledger) liveOf(d dim, key string) *live {
	entry := l.live[d][key]
	if entry == nil {
		entry = newLive()
		l.live[d][key] = entry
	}
	return entry
}

func (v *live) touch(flow *Flow) {
	v.Connections++
	v.Rate.add(flow.UpRate, flow.DownRate)
}

func (l *Ledger) remember(id Identity, at time.Time) {
	l.idents[id.Key] = identSeen{Identity: id, at: at}
}

// pruneIdents forgets the consumers no bucket can still hold once there are more than maxIdents.
func (l *Ledger) pruneIdents(at time.Time) {
	if len(l.idents) <= maxIdents {
		return
	}
	for key, seen := range l.idents {
		if at.Sub(seen.at) > identMaxAge {
			delete(l.idents, key)
		}
	}
}

func joinHops(hops []string) string {
	out := ""
	for index, hop := range hops {
		if index > 0 {
			out += "\x00"
		}
		out += hop
	}
	return out
}

func ruleText(rule, payload string) string {
	if payload == "" {
		return rule
	}
	return rule + "," + payload
}

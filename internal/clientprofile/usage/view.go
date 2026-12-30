package usage

import (
	"errors"
	"sort"
	"strings"
	"time"
)

// Window is how far back a view sums.
type Window string

const (
	Window15m Window = "15m"
	Window1h  Window = "1h"
	Window24h Window = "24h"
)

var ErrWindow = errors.New("window must be 15m, 1h or 24h")

// ParseWindow reads the window query; empty is 1h.
func ParseWindow(value string) (Window, error) {
	switch Window(value) {
	case "":
		return Window1h, nil
	case Window15m, Window1h, Window24h:
		return Window(value), nil
	}
	return "", ErrWindow
}

func (w Window) span() (points int, step time.Duration) {
	switch w {
	case Window15m:
		return 15, time.Minute
	case Window24h:
		return hourSlots, time.Hour
	}
	return minuteSlots, time.Minute
}

const (
	maxConsumers = 100
	maxNodes     = 100
	maxRefs      = 8
	// liveFresh: a sample older than this shows no live rate or connection.
	liveFresh = 5 * time.Second
)

// Point is one step of a series: its start and the bytes in it.
type Point struct {
	At time.Time `json:"at"`
	Counter
}

// Chain is one distinct route of a consumer's live connections, outermost group first, node last.
type Chain struct {
	Hops        []string `json:"hops"`
	Rule        string   `json:"rule"`
	Connections int      `json:"connections"`
}

// Usage is one key's numbers: bytes in the window, the live rate and connections, and bytes per step.
type Usage struct {
	Bytes       Counter `json:"bytes"`
	Rate        Counter `json:"rate"`
	Connections int     `json:"connections"`
	Spark       []int64 `json:"spark"`
}

type ConsumerView struct {
	Identity
	Usage
	Groups []string `json:"groups"`
	Nodes  []string `json:"nodes"`
	Chains []Chain  `json:"chains"`
}

// FlowView is a group or a node; Consumers are consumer keys, the busiest first.
type FlowView struct {
	Name string `json:"name"`
	Usage
	Consumers []string `json:"consumers"`
	// Recent are the consumer keys that went through it in the window, most bytes first.
	Recent []string `json:"recent"`
	Groups []string `json:"groups,omitempty"`
	Nodes  []string `json:"nodes,omitempty"`
}

type View struct {
	Window    Window         `json:"window"`
	Step      int            `json:"stepSeconds"`
	SampledAt *time.Time     `json:"sampledAt,omitempty"`
	Total     Counter        `json:"total"`
	Series    []Point        `json:"series"`
	Consumers []ConsumerView `json:"consumers"`
	Groups    []FlowView     `json:"groups"`
	Nodes     []FlowView     `json:"nodes"`
}

// windowSums is every key's usage in a window, live numbers joined when the newest sample is fresh.
type windowSums struct {
	sums  [dimCount]map[string]*Usage
	fresh bool
}

// View sums the buckets of the window ending at now and joins the live sample when it is fresh.
func (l *Ledger) View(now time.Time, window Window) View {
	l.mu.Lock()
	defer l.mu.Unlock()
	view, sums := l.sum(now, window)
	view.Consumers = l.consumers(sums.sums[dimConsumer], sums.fresh)
	view.Groups = l.flows(dimGroup, sums, len(sums.sums[dimGroup]))
	view.Nodes = l.flows(dimNode, sums, maxNodes)
	return view
}

// NodeUsage is every node that carried traffic in the window or carries it now, by name; the fleet table
// joins it with all members, so it is not cut to the busiest maxNodes.
func (l *Ledger) NodeUsage(now time.Time, window Window) map[string]FlowView {
	l.mu.Lock()
	defer l.mu.Unlock()
	_, sums := l.sum(now, window)
	out := make(map[string]FlowView, len(sums.sums[dimNode]))
	for _, flow := range l.flows(dimNode, sums, len(sums.sums[dimNode])) {
		out[flow.Name] = flow
	}
	return out
}

// Consumer is the identity behind a consumer key, or false once it aged out.
func (l *Ledger) Consumer(key string) (Identity, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	seen, ok := l.idents[key]
	return seen.Identity, ok
}

func (l *Ledger) sum(now time.Time, window Window) (View, windowSums) {
	points, step := window.span()
	view := View{Window: window, Step: int(step.Seconds()), Series: make([]Point, points)}
	var sums windowSums
	for index := range sums.sums {
		sums.sums[index] = map[string]*Usage{}
	}
	newest := now.Truncate(step)
	for index := 0; index < points; index++ {
		start := newest.Add(-time.Duration(points-1-index) * step)
		view.Series[index].At = start
		b := l.find(start, step == time.Hour)
		if b == nil {
			continue
		}
		view.Series[index].Counter = b.total
		view.Total.add(b.total.Up, b.total.Down)
		for d := range b.dims {
			for key, counter := range b.dims[d] {
				entry := sums.sums[d][key]
				if entry == nil {
					entry = &Usage{Spark: make([]int64, points)}
					sums.sums[d][key] = entry
				}
				entry.Bytes.add(counter.Up, counter.Down)
				entry.Spark[index] = counter.Up + counter.Down
			}
		}
	}
	sums.fresh = !l.sampledAt.IsZero() && now.Sub(l.sampledAt) <= liveFresh
	if !l.sampledAt.IsZero() {
		at := l.sampledAt
		view.SampledAt = &at
	}
	if sums.fresh {
		for d := range l.live {
			for key, current := range l.live[d] {
				entry := sums.sums[d][key]
				if entry == nil {
					entry = &Usage{Spark: make([]int64, points)}
					sums.sums[d][key] = entry
				}
				entry.Rate, entry.Connections = current.Rate, current.Connections
			}
		}
	}
	return view, sums
}

func (l *Ledger) find(start time.Time, hourly bool) *bucket {
	var b *bucket
	if hourly {
		b = &l.hours[(start.Unix()/3600)%hourSlots]
	} else {
		b = &l.minutes[(start.Unix()/60)%minuteSlots]
	}
	if !b.start.Equal(start) {
		return nil
	}
	return b
}

func (l *Ledger) consumers(sums map[string]*Usage, fresh bool) []ConsumerView {
	keys := busiest(sums, maxConsumers)
	out := make([]ConsumerView, 0, len(keys))
	for _, key := range keys {
		item := ConsumerView{Usage: *sums[key], Groups: []string{}, Nodes: []string{}, Chains: []Chain{}}
		if seen, ok := l.idents[key]; ok {
			item.Identity = seen.Identity
		} else {
			item.Identity = Identity{Key: key, Label: key, Kind: KindLocal}
		}
		if key == Other {
			item.Identity = Identity{Key: Other, Label: "其他", Kind: KindLocal}
		}
		if current := l.live[dimConsumer][key]; fresh && current != nil {
			item.Groups, item.Nodes = sorted(current.Groups, maxRefs), sorted(current.Nodes, maxRefs)
			item.Chains = topChains(current.Chains)
		}
		out = append(out, item)
	}
	return out
}

func (l *Ledger) flows(d dim, sums windowSums, limit int) []FlowView {
	keys := busiest(sums.sums[d], limit)
	recent := recentUsers(sums.sums[pairDim(d)])
	out := make([]FlowView, 0, len(keys))
	for _, key := range keys {
		item := FlowView{Name: key, Usage: *sums.sums[d][key], Consumers: []string{}, Recent: recent[key]}
		if item.Recent == nil {
			item.Recent = []string{}
		}
		if current := l.live[d][key]; sums.fresh && current != nil {
			item.Consumers = sorted(current.Consumers, maxRefs)
			if d == dimNode {
				item.Groups = sorted(current.Groups, maxRefs)
			} else {
				item.Nodes = sorted(current.Nodes, maxRefs)
			}
		}
		out = append(out, item)
	}
	return out
}

func pairDim(d dim) dim {
	if d == dimNode {
		return dimNodeUser
	}
	return dimGroupUser
}

// recentUsers splits the pair sums into, per node or group, the consumers that used it in the window,
// most bytes first, at most maxRefs.
func recentUsers(pairs map[string]*Usage) map[string][]string {
	type user struct {
		key   string
		bytes int64
	}
	byName := map[string][]user{}
	for key, entry := range pairs {
		name, consumer, ok := strings.Cut(key, "\x00")
		if !ok {
			continue // the overflow key of a full bucket names no pair
		}
		byName[name] = append(byName[name], user{consumer, entry.Bytes.Up + entry.Bytes.Down})
	}
	out := make(map[string][]string, len(byName))
	for name, users := range byName {
		sort.Slice(users, func(a, b int) bool {
			if users[a].bytes != users[b].bytes {
				return users[a].bytes > users[b].bytes
			}
			return users[a].key < users[b].key
		})
		if len(users) > maxRefs {
			users = users[:maxRefs]
		}
		keys := make([]string, len(users))
		for index, entry := range users {
			keys[index] = entry.key
		}
		out[name] = keys
	}
	return out
}

// busiest orders keys by live rate, then bytes in the window, then name, and keeps limit of them.
func busiest(sums map[string]*Usage, limit int) []string {
	keys := make([]string, 0, len(sums))
	for key := range sums {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(a, b int) bool {
		left, right := sums[keys[a]], sums[keys[b]]
		if lr, rr := left.Rate.Up+left.Rate.Down, right.Rate.Up+right.Rate.Down; lr != rr {
			return lr > rr
		}
		if lb, rb := left.Bytes.Up+left.Bytes.Down, right.Bytes.Up+right.Bytes.Down; lb != rb {
			return lb > rb
		}
		if left.Connections != right.Connections {
			return left.Connections > right.Connections
		}
		return keys[a] < keys[b]
	})
	if len(keys) > limit {
		keys = keys[:limit]
	}
	return keys
}

func sorted(set map[string]bool, limit int) []string {
	out := make([]string, 0, len(set))
	for key := range set {
		out = append(out, key)
	}
	sort.Strings(out)
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

func topChains(chains map[string]*chainCount) []Chain {
	out := make([]Chain, 0, len(chains))
	for _, chain := range chains {
		out = append(out, Chain{Hops: chain.hops, Rule: chain.rule, Connections: chain.count})
	}
	sort.Slice(out, func(a, b int) bool {
		if out[a].Connections != out[b].Connections {
			return out[a].Connections > out[b].Connections
		}
		return joinHops(out[a].Hops)+out[a].Rule < joinHops(out[b].Hops)+out[b].Rule
	})
	if len(out) > maxChains {
		out = out[:maxChains]
	}
	return out
}

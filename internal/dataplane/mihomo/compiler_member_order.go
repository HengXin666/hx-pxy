package mihomo

import (
	"sort"
	"sync"

	"github.com/HengXin666/hx-pxy/internal/pipeline"
	"github.com/HengXin666/hx-pxy/internal/proxygroup"
)

// memberOrderIsPriority reports whether Mihomo reads meaning into the order
// of a group's members: a select group defaults to its first member and a
// fallback group tries them in order. url-test and every load-balance variant
// (round-robin, consistent-hashing, sticky-sessions) test and pick on their
// own, so for them the order carries no meaning.
func memberOrderIsPriority(strategy string) bool {
	switch strategy {
	case "url-test", "round-robin", "consistent-hashing", "sticky-sessions":
		return false
	}
	return true
}

// stabilizeNodeMembers sorts the node members of a group whose order carries
// no meaning, so latency decides which nodes are kept but not where they sit.
// Without it every probe round reorders the list, changes the document bytes
// and makes Apply reload Mihomo (issue #81). Node member names are
// hx-node-<fingerprint>, optionally with a per-group derived suffix, so the
// sort is by node identity. Hashing load-balance variants also gain from
// this: a stable list keeps each flow on the same node between applies.
func stabilizeNodeMembers(strategy string, nodeMembers []string) {
	if memberOrderIsPriority(strategy) {
		return
	}
	sort.Strings(nodeMembers)
}

// Select groups (strategy "manual") are the other half of issue #81: Mihomo
// defaults a select group to its first member, so the order matters and
// cannot be sorted by name, yet emitting it in pure latency order still
// rewrote the document, and reloaded Mihomo, every probe round (issue #83).
// Their latency-sorted pool members are therefore sticky: the order the last
// applied document carried is kept for the members still present, newcomers
// are appended in latency order, and the whole list only re-sorts by latency
// when the fastest member beats the current first member by a clear margin.
// fallback groups are untouched: their order is a priority list and must
// follow latency exactly.
const (
	// stickyMinGainMS and stickyMinGainRatio are the default margin: the
	// fastest member must be faster than the current first one by more than
	// 50 ms and by more than 30% of the first one's latency. Probe jitter on a
	// healthy node stays well inside both; a node that really degraded leaves
	// both behind. A group with retain.margin > 0 uses that margin instead,
	// in milliseconds like Retain's own latency comparison.
	stickyMinGainMS    = 50
	stickyMinGainRatio = 0.30
)

// selectOrderMemory is the node member order of every select group in the
// last document Mihomo accepted, keyed by group id. It lives in memory only:
// the Manager sets it after each successful apply, so it is exactly what
// Mihomo serves, and a daemon restart simply starts from latency order
// again (one reload at most). The zero value is ready to use.
type selectOrderMemory struct {
	mu     sync.Mutex
	orders map[string][]string
}

func (m *selectOrderMemory) lookup(groupID string) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.orders[groupID]
}

// remember replaces the memory with the orders of an applied document;
// groups that are gone are forgotten with it.
func (m *selectOrderMemory) remember(orders map[string][]string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.orders = orders
}

// rememberAppliedOrder is called by the Manager once Mihomo accepted
// compiled; the next compile keeps select group order from it.
func (c *Compiler) rememberAppliedOrder(compiled Compiled) {
	c.selectOrder.remember(compiled.SelectOrder)
}

// stickyOrderApplies reports whether a group's node members are a
// latency-sorted pool whose order should be sticky.
func stickyOrderApplies(strategy string, spec proxygroup.SourceSpec) bool {
	return strategy == "manual" && len(spec.SubscriptionIDs) > 0 && spec.SortBy != "name"
}

// stickyBeats reports whether challenger is faster than incumbent by a clear
// margin. A challenger without a sample never beats; an incumbent without
// one loses to any sampled challenger.
func stickyBeats(challenger, incumbent *int, retain *pipeline.RetainSpec) bool {
	if challenger == nil {
		return false
	}
	if incumbent == nil {
		return true
	}
	gain := float64(*incumbent - *challenger)
	if retain != nil && retain.Margin > 0 {
		return gain > retain.Margin
	}
	return gain > stickyMinGainMS && gain > stickyMinGainRatio*float64(*incumbent)
}

// stickyLatencyOrder orders current (in latency order, fastest first) from
// previous: previous members still present keep their order, newcomers
// follow in latency order, removed members drop out. When the fastest member
// clearly beats the member that would be first, the latency order is taken
// whole, since that apply reloads anyway.
func stickyLatencyOrder(previous, current []string, latency map[string]*int, retain *pipeline.RetainSpec) []string {
	if len(previous) == 0 || len(current) == 0 {
		return current
	}
	present := make(map[string]bool, len(current))
	for _, name := range current {
		present[name] = true
	}
	ordered := make([]string, 0, len(current))
	kept := make(map[string]bool, len(previous))
	for _, name := range previous {
		if present[name] && !kept[name] {
			kept[name] = true
			ordered = append(ordered, name)
		}
	}
	for _, name := range current {
		if !kept[name] {
			ordered = append(ordered, name)
		}
	}
	if ordered[0] != current[0] && stickyBeats(latency[current[0]], latency[ordered[0]], retain) {
		return current
	}
	return ordered
}

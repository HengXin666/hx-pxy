package mihomo

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

// The TUN bypass route keeper keeps the real addresses of the client TUN
// bypass domains off the TUN: one ip rule per address, "to <ip> lookup main"
// at priority 8990, ahead of the rules Mihomo's auto-route owns (9000 and
// up). Traffic to those addresses then takes the main table, so the kernel
// picks the physical NIC and its source address at connect time, and the
// connection never depends on Mihomo: a reload or restart of the data plane
// or of hx-pxyd leaves it alone. The keeper only ever touches rules carrying
// its own protocol number and priority, never flushes them on stop or
// reload, and drops an address 24 hours after it was last seen in Mihomo's DNS
// answers or, for apps with their own HTTPDNS, in a live connection to a
// bypass domain (tun_bypass_learn.go).

const (
	// TUNBypassInterval is how often the keeper re-resolves the bypass domains.
	TUNBypassInterval = 15 * time.Second
	// tunBypassRetention is how long an address stays routed after the last
	// answer that carried it; Tencent and CDN answers rotate, and a client
	// may keep using an address long after its TTL.
	tunBypassRetention = 24 * time.Hour
	// tunBypassRulePriority sits just ahead of Mihomo's auto-route rules.
	tunBypassRulePriority = 8990
	// tunBypassRuleProtocol is the rtnetlink protocol (FRA_PROTOCOL, `ip rule
	// ... protocol 161`) that marks a rule as this keeper's own; 161 is not
	// assigned in iproute2's rt_protos.
	tunBypassRuleProtocol = 0xa1
	// tunBypassMainTable is RT_TABLE_MAIN.
	tunBypassMainTable = 254
	// tunBypassMaxAddresses bounds the state; the oldest addresses go first.
	tunBypassMaxAddresses = 4096
	tunBypassStateFile    = "tun-bypass-routes.json"
	tunBypassSaveEvery    = 10 * time.Minute
	tunBypassQueryTimeout = 5 * time.Second
)

// errRoutePermission is a rule change the kernel refused for lack of
// CAP_NET_ADMIN.
var errRoutePermission = errors.New("no permission to change ip rules")

// fibRule is one policy routing rule as the keeper sees it.
type fibRule struct {
	Dst      netip.Prefix
	Priority uint32
	Protocol uint8
	Table    uint32
}

func (r fibRule) ours() bool {
	return r.Priority == tunBypassRulePriority && r.Protocol == tunBypassRuleProtocol
}

// ruleTable is the kernel's policy routing rules (netlink on Linux).
type ruleTable interface {
	List(ctx context.Context) ([]fibRule, error)
	Add(ctx context.Context, rule fibRule) error
	Del(ctx context.Context, rule fibRule) error
}

// bypassResolver answers a domain's addresses from Mihomo's own DNS.
type bypassResolver func(ctx context.Context, domain string) ([]netip.Addr, error)

// tunBypassShared is what Apply and the status read share with the keeper
// goroutine, under its own mutex: the domains of the last applied document
// and the reason the rules cannot be kept.
type tunBypassShared struct {
	mu         sync.Mutex
	domains    []string
	configured bool
	reason     string
	kick       chan struct{}
}

func (s *tunBypassShared) signal() chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.kick == nil {
		s.kick = make(chan struct{}, 1)
	}
	return s.kick
}

// publish records the bypass domains of a document Mihomo accepted and wakes
// the keeper without blocking.
func (s *tunBypassShared) publish(domains []string) {
	kick := s.signal()
	s.mu.Lock()
	s.domains = slices.Clone(domains)
	s.configured = true
	s.mu.Unlock()
	select {
	case kick <- struct{}{}:
	default:
	}
}

func (s *tunBypassShared) snapshot() ([]string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.domains), s.configured
}

func (s *tunBypassShared) setReason(reason string) {
	s.mu.Lock()
	s.reason = reason
	s.mu.Unlock()
}

func (s *tunBypassShared) currentReason() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reason
}

// RunTUNBypassRoutes keeps the bypass rules until ctx ends: after each apply
// and every TUNBypassInterval. Without a client layer or off Linux it only
// waits, because the caller restarts a background task that returns early.
/*
客户端 TUN 按域名 / 网段 / UID 真正绕过
.agents/notes/implemented/feature/2026-12-20-client-tun-bypass.md
*/
func (m *Manager) RunTUNBypassRoutes(ctx context.Context) error {
	table := newSystemRuleTable()
	if m.compiler.client == nil || table == nil {
		<-ctx.Done()
		return nil
	}
	keeper := newTUNBypassKeeper(table, m.resolveBypassDomain, filepath.Join(m.runtimeDir, tunBypassStateFile), m.logger)
	keeper.learn = m.learnBypassConnections
	return keeper.run(ctx, &m.bypass, TUNBypassInterval)
}

// resolveBypassDomain asks the running Mihomo's DNS for A and AAAA answers.
func (m *Manager) resolveBypassDomain(ctx context.Context, domain string) ([]netip.Addr, error) {
	var addrs []netip.Addr
	var firstErr error
	for _, kind := range []string{"A", "AAAA"} {
		var answer struct {
			Answer []struct {
				Type int    `json:"type"`
				Data string `json:"data"`
			} `json:"Answer"`
		}
		query := map[string][]string{"name": {domain}, "type": {kind}}
		if _, err := m.controllerCall(ctx, "GET", "/dns/query", query, tunBypassQueryTimeout, &answer); err != nil {
			firstErr = errors.Join(firstErr, err)
			continue
		}
		for _, record := range answer.Answer {
			if record.Type != 1 && record.Type != 28 {
				continue
			}
			if addr, err := netip.ParseAddr(record.Data); err == nil {
				addrs = append(addrs, addr)
			}
		}
	}
	if len(addrs) == 0 && firstErr != nil {
		return nil, firstErr
	}
	return addrs, nil
}

type bypassKey struct {
	Domain string
	Addr   netip.Addr
}

// tunBypassKeeper is owned by the RunTUNBypassRoutes goroutine; seen is only
// touched there.
type tunBypassKeeper struct {
	table     ruleTable
	resolve   bypassResolver
	learn     bypassLearner // optional: addresses from live connections
	statePath string
	logger    *slog.Logger
	now       func() time.Time

	seen      map[bypassKey]time.Time
	loaded    bool
	lastSave  time.Time
	lastError string
}

func newTUNBypassKeeper(table ruleTable, resolve bypassResolver, statePath string, logger *slog.Logger) *tunBypassKeeper {
	if logger == nil {
		logger = slog.Default()
	}
	return &tunBypassKeeper{table: table, resolve: resolve, statePath: statePath, logger: logger, now: time.Now,
		seen: map[bypassKey]time.Time{}}
}

func (k *tunBypassKeeper) run(ctx context.Context, shared *tunBypassShared, interval time.Duration) error {
	kick := shared.signal()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-kick:
		case <-ticker.C:
		}
		domains, configured := shared.snapshot()
		if !configured {
			// Nothing applied yet since start: the rules left by the last
			// run stay until a document says which domains still count.
			continue
		}
		shared.setReason(k.step(ctx, domains))
	}
}

// step resolves the domains, updates the state and reconciles the rules; it
// returns the status reason (empty when the rules are kept).
func (k *tunBypassKeeper) step(ctx context.Context, domains []string) string {
	k.load()
	now := k.now()
	configured := make(map[string]bool, len(domains))
	for _, domain := range domains {
		configured[domain] = true
	}
	changed := false
	for key, seen := range k.seen {
		if !configured[key.Domain] || now.Sub(seen) > tunBypassRetention {
			delete(k.seen, key)
			changed = true
		}
	}
	for _, domain := range domains {
		queryCtx, cancel := context.WithTimeout(ctx, 2*tunBypassQueryTimeout)
		addrs, err := k.resolve(queryCtx, domain)
		cancel()
		if err != nil {
			// Not running yet, or the answer failed: known addresses stay.
			continue
		}
		changed = k.note(domain, addrs, now) || changed
	}
	if k.learn != nil {
		learnCtx, cancel := context.WithTimeout(ctx, 2*tunBypassQueryTimeout)
		learned := k.learn(learnCtx, domains)
		cancel()
		for _, domain := range domains {
			changed = k.note(domain, learned[domain], now) || changed
		}
	}
	changed = k.trim() || changed
	if changed || now.Sub(k.lastSave) >= tunBypassSaveEvery {
		k.save(now)
	}
	return k.reconcile(ctx)
}

// note marks addrs as seen for domain now; it reports a new address.
func (k *tunBypassKeeper) note(domain string, addrs []netip.Addr, now time.Time) bool {
	changed := false
	for _, addr := range addrs {
		addr = addr.Unmap()
		if !bypassRoutable(addr) {
			continue
		}
		key := bypassKey{Domain: domain, Addr: addr}
		if _, known := k.seen[key]; !known {
			changed = true
		}
		k.seen[key] = now
	}
	return changed
}

// bypassRoutable leaves out addresses that must not be pinned to the main
// table: fake-ip ones (198.18.0.0/15, a profile in fake-ip whitelist mode)
// and private ones, which the TUN already leaves to the system routes.
func bypassRoutable(addr netip.Addr) bool {
	if !addr.IsValid() || !addr.IsGlobalUnicast() || addr.IsPrivate() {
		return false
	}
	return !netip.MustParsePrefix("198.18.0.0/15").Contains(addr)
}

// trim drops the oldest addresses beyond tunBypassMaxAddresses.
func (k *tunBypassKeeper) trim() bool {
	if len(k.seen) <= tunBypassMaxAddresses {
		return false
	}
	keys := make([]bypassKey, 0, len(k.seen))
	for key := range k.seen {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool { return k.seen[keys[i]].Before(k.seen[keys[j]]) })
	for _, key := range keys[:len(keys)-tunBypassMaxAddresses] {
		delete(k.seen, key)
	}
	return true
}

func (k *tunBypassKeeper) reconcile(ctx context.Context) string {
	desired := make(map[netip.Prefix]struct{}, len(k.seen))
	for key := range k.seen {
		desired[netip.PrefixFrom(key.Addr, key.Addr.BitLen())] = struct{}{}
	}
	rules, err := k.table.List(ctx)
	if err != nil {
		return k.fail("list ip rules", err)
	}
	have := make(map[netip.Prefix]fibRule)
	for _, rule := range rules {
		if rule.ours() {
			have[rule.Dst] = rule
		}
	}
	for prefix := range desired {
		if _, ok := have[prefix]; ok {
			continue
		}
		rule := fibRule{Dst: prefix, Priority: tunBypassRulePriority, Protocol: tunBypassRuleProtocol, Table: tunBypassMainTable}
		if err := k.table.Add(ctx, rule); err != nil {
			return k.fail("add ip rule", err)
		}
	}
	for prefix, rule := range have {
		if _, ok := desired[prefix]; ok {
			continue
		}
		if err := k.table.Del(ctx, rule); err != nil {
			return k.fail("delete ip rule", err)
		}
	}
	if k.lastError != "" {
		k.logger.Info("tun bypass routes kept again", "component", "dataplane")
		k.lastError = ""
	}
	return ""
}

// fail logs a failure once per streak and maps it to a status reason; the
// next tick retries.
func (k *tunBypassKeeper) fail(action string, err error) string {
	if message := action + ": " + err.Error(); message != k.lastError {
		k.logger.Warn("tun bypass routes not kept; retrying next tick", "component", "dataplane", "action", action, "error", err)
		k.lastError = message
	}
	if errors.Is(err, errRoutePermission) {
		return clientprofile.TUNReasonNoCapability
	}
	return "route_error"
}

// tunBypassState is the state file: every address with when it was last seen.
type tunBypassState struct {
	Entries []tunBypassEntry `json:"entries"`
}

type tunBypassEntry struct {
	Domain   string    `json:"domain"`
	Addr     string    `json:"addr"`
	LastSeen time.Time `json:"lastSeen"`
}

// load reads the state file once, so a restart keeps the addresses seen
// before it; a missing or broken file starts empty.
func (k *tunBypassKeeper) load() {
	if k.loaded {
		return
	}
	k.loaded = true
	raw, err := os.ReadFile(k.statePath)
	if err != nil {
		return
	}
	var state tunBypassState
	if err := json.Unmarshal(raw, &state); err != nil {
		k.logger.Warn("tun bypass state unreadable; starting empty", "component", "dataplane", "error", err)
		return
	}
	for _, entry := range state.Entries {
		if addr, err := netip.ParseAddr(entry.Addr); err == nil && entry.Domain != "" {
			k.seen[bypassKey{Domain: entry.Domain, Addr: addr}] = entry.LastSeen
		}
	}
	k.lastSave = k.now()
}

func (k *tunBypassKeeper) save(now time.Time) {
	state := tunBypassState{Entries: make([]tunBypassEntry, 0, len(k.seen))}
	for key, seen := range k.seen {
		state.Entries = append(state.Entries, tunBypassEntry{Domain: key.Domain, Addr: key.Addr.String(), LastSeen: seen.UTC()})
	}
	sort.Slice(state.Entries, func(i, j int) bool {
		if state.Entries[i].Domain != state.Entries[j].Domain {
			return state.Entries[i].Domain < state.Entries[j].Domain
		}
		return state.Entries[i].Addr < state.Entries[j].Addr
	})
	encoded, err := json.MarshalIndent(state, "", "  ")
	if err == nil {
		err = os.MkdirAll(filepath.Dir(k.statePath), 0o700)
	}
	if err == nil {
		err = writeFileAtomic(k.statePath, encoded, 0o600)
	}
	if err != nil {
		k.logger.Warn("save tun bypass state failed", "component", "dataplane", "error", err)
		return
	}
	k.lastSave = now
}

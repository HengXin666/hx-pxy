package clientprofile

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/HengXin666/hx-pxy/internal/clientprofile/smartpick"
	"github.com/HengXin666/hx-pxy/internal/ipaudit"
)

var smartPickStartDelay = 3 * time.Minute

// smartFacts is what one round (or one GET) reads once: the running groups,
// the entry group, the stored audits and speeds, and the user's picks.
type smartFacts struct {
	groups  map[string]Group
	entry   string
	audits  map[string]IPAuditSummary
	speeds  map[string]NodeSpeed
	pinned  map[string]string // group -> member the user picked, active profile
	isGroup map[string]bool
}

func (s *Service) smartFacts(ctx context.Context) (smartFacts, error) {
	facts := smartFacts{groups: map[string]Group{}, audits: map[string]IPAuditSummary{}, pinned: map[string]string{},
		isGroup: map[string]bool{}}
	groups, err := s.dataplane.ClientGroups(ctx)
	if err != nil {
		return facts, err
	}
	for _, group := range groups {
		facts.groups[group.Name], facts.isGroup[group.Name] = group, true
	}
	facts.entry = s.matchTarget(ctx, facts.groups)
	audits, err := s.IPAudits(ctx, "", "")
	if err != nil {
		return facts, err
	}
	for _, audit := range audits {
		facts.audits[audit.Node] = audit
	}
	if facts.speeds, err = s.NodeSpeeds(ctx); err != nil {
		return facts, err
	}
	settings, err := s.Settings(ctx)
	if err != nil {
		return facts, err
	}
	if settings.ActiveProfile != "" {
		selections, err := s.repository.ListClientSelections(ctx, settings.ActiveProfile)
		if err != nil {
			return facts, err
		}
		for _, selection := range selections {
			facts.pinned[selection.GroupName] = selection.Now
		}
	}
	return facts, nil
}

// group is the select group a purpose moves.
func (f smartFacts) group(purpose string) (Group, bool) {
	name := f.entry
	if purpose != PurposeDefault {
		name = ""
		for _, info := range ipaudit.Classes {
			if string(info.ID) == purpose {
				name = info.Group
			}
		}
	}
	group, ok := f.groups[name]
	if !ok || name == "" || !strings.EqualFold(group.Type, "select") {
		return Group{}, false
	}
	return group, true
}

// regionOf is where a node exits: the audit's country, else what its name says.
func (f smartFacts) regionOf(member GroupMember) string {
	if audit, ok := f.audits[member.Name]; ok && audit.Country != "" {
		return strings.ToUpper(audit.Country)
	}
	return strings.ToUpper(member.Region)
}

// candidates are the group's own nodes in region: no nested group, built-in
// policy, hidden group, egress member or subscription info line.
func (f smartFacts) candidates(group Group, region string) []GroupMember {
	out := []GroupMember{}
	for _, member := range group.All {
		name := strings.TrimSpace(member.Name)
		if name == "" || f.isGroup[name] || builtinProxy(name) || HiddenGroup(name) || member.Origin == "egress" || member.Placeholder {
			continue
		}
		if region != RegionAny && f.regionOf(member) != region {
			continue
		}
		out = append(out, member)
	}
	return out
}

// regions are the regions the group's nodes exit in, sorted.
func (f smartFacts) regions(group Group) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, member := range f.candidates(group, RegionAny) {
		if region := f.regionOf(member); region != "" && !seen[region] {
			seen[region] = true
			out = append(out, region)
		}
	}
	sort.Strings(out)
	return out
}

// inputs pairs each candidate that answered with its speed and band; delays
// are a fresh URL test when there is one, else the data plane's last.
func (f smartFacts) inputs(members []GroupMember, delays map[string]int) []smartpick.Input {
	out := []smartpick.Input{}
	for _, member := range members {
		delay := member.Delay
		if fresh, ok := delays[member.Name]; ok {
			delay = fresh
		}
		if delay <= 0 {
			continue
		}
		in := smartpick.Input{Node: member.Name, DelayMs: delay, Band: ipaudit.BandUnknown}
		if speed, ok := f.speeds[member.Name]; ok {
			in.MedianBytesPerSec, in.SpeedKnown = speed.MedianBytesPerSec, true
		}
		if audit, ok := f.audits[member.Name]; ok && audit.Band != "" {
			in.Band = audit.Band
		}
		out = append(out, in)
	}
	return out
}

func (s *Service) startSmartPick() {
	if s.dataplane == nil {
		return
	}
	picker := s.smart
	picker.mu.Lock()
	defer picker.mu.Unlock()
	if picker.done != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	picker.cancel, picker.done = cancel, make(chan struct{})
	go s.smartPickLoop(ctx, picker.done)
}

func (s *Service) stopSmartPick() {
	s.smart.mu.Lock()
	cancel, done := s.smart.cancel, s.smart.done
	s.smart.mu.Unlock()
	if cancel != nil {
		cancel()
		<-done
	}
}

func (s *Service) wakeSmartPick(id string) {
	select {
	case s.smart.wake <- id:
	default:
	}
}

// smartPickLoop ticks with the speed sampler's cadence (sampleTick, jittered).
// A wake (enable, unpin) evaluates only that slot, whose state was just reset,
// so a confirmed switch always needs a tick.
func (s *Service) smartPickLoop(ctx context.Context, done chan struct{}) {
	defer close(done)
	timer := time.NewTimer(smartPickStartDelay)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case id := <-s.smart.wake:
			s.smartPickSlots(ctx, []string{id})
			continue
		case <-timer.C:
		}
		s.smartPickRound(ctx)
		wait := jittered(sampleTick)
		s.smart.mu.Lock()
		s.smart.nextAt = s.now().Add(wait)
		s.smart.mu.Unlock()
		timer.Reset(wait)
	}
}

// smartPickRound evaluates up to smartPickSlotsPerRound enabled slots, round
// robin; it yields to a running or just finished user test like the sampler.
func (s *Service) smartPickRound(ctx context.Context) {
	if s.speed != nil && s.sampleUnsettled() > 0 {
		return
	}
	enabled, err := s.smartEnabled(ctx)
	if err != nil || len(enabled) == 0 {
		return
	}
	ids := make([]string, 0, len(enabled))
	for id := range enabled {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	s.smart.mu.Lock()
	start := s.smart.cursor % len(ids)
	count := min(smartPickSlotsPerRound, len(ids))
	s.smart.cursor = (start + count) % len(ids)
	s.smart.mu.Unlock()
	batch := make([]string, 0, count)
	for i := range count {
		batch = append(batch, ids[(start+i)%len(ids)])
	}
	s.smartPickSlots(ctx, batch)
}

func (s *Service) smartPickSlots(ctx context.Context, ids []string) {
	enabled, err := s.smartEnabled(ctx)
	if err != nil {
		return
	}
	facts, err := s.smartFacts(ctx)
	if err != nil {
		s.logger.Warn("smart pick read failed", "component", "clientprofile", "error", err)
		return
	}
	for _, id := range ids {
		if enabled[id] {
			s.evaluateSlot(ctx, id, facts)
		}
	}
}

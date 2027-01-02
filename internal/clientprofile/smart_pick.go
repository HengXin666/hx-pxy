package clientprofile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/HengXin666/hx-pxy/internal/clientprofile/board"
	"github.com/HengXin666/hx-pxy/internal/clientprofile/smartpick"
	"github.com/HengXin666/hx-pxy/internal/ipaudit"
	"github.com/HengXin666/hx-pxy/internal/store"
)

// Smart selection (#254, docs/CLIENT.md 智能选配): a slot is one purpose (the
// entry group, or one IP audit class group) narrowed to one exit region. An
// enabled slot keeps its group on the best scoring node of that region
// (smartpick), rounds run on the speed sampler's cadence, and a node the user
// picked by hand pins the group until the user unpins it. A select group has
// one member selected, so each purpose has at most one enabled region.

// SmartPickMetadataKey holds the enabled slots: {"slots": ["ai:JP", …]}.
const SmartPickMetadataKey = "client_smart_pick"

// PurposeDefault is the entry group: the target of the MATCH rule.
const PurposeDefault = "default"

// RegionAny is a slot that takes every region.
const RegionAny = "any"

// smartPickSlotsPerRound bounds how many slots one tick evaluates; the rest
// wait for the next tick, round robin.
const smartPickSlotsPerRound = 4

// SmartSwitch is the last move a slot made.
type SmartSwitch struct {
	From   string    `json:"from"`
	To     string    `json:"to"`
	Reason string    `json:"reason"`
	At     time.Time `json:"at"`
}

// SmartSlot is one slot of GET /smart-pick (CLIENT_API §3.15).
type SmartSlot struct {
	ID           string `json:"id"`
	Purpose      string `json:"purpose"`
	PurposeLabel string `json:"purposeLabel"`
	Region       string `json:"region"`
	RegionLabel  string `json:"regionLabel"`
	// Group is the select group the slot moves; empty while the running document has none for the purpose
	Group   string `json:"group"`
	Enabled bool   `json:"enabled"`
	// Pinned: the user picked Current by hand; the slot does not move until unpinned
	Pinned     bool                 `json:"pinned"`
	Current    string               `json:"current"`
	Candidates int                  `json:"candidates"`
	Reason     string               `json:"reason"`
	Score      *smartpick.Breakdown `json:"score,omitempty"` // the current node's
	Best       *smartpick.Breakdown `json:"best,omitempty"`
	Pending    *smartpick.Pending   `json:"pending,omitempty"`
	LastSwitch *SmartSwitch         `json:"lastSwitch,omitempty"`
	RoundAt    *time.Time           `json:"roundAt,omitempty"`
}

// SmartPickView is GET /smart-pick.
type SmartPickView struct {
	Weights       smartpick.Weights `json:"weights"`
	SwitchMargin  float64           `json:"switchMargin"`
	ConfirmRounds int               `json:"confirmRounds"`
	SlotsPerRound int               `json:"slotsPerRound"`
	NextAt        *time.Time        `json:"nextAt,omitempty"`
	Slots         []SmartSlot       `json:"slots"`
}

type smartSlotState struct {
	pick       string
	pending    smartpick.Pending
	reason     string
	score      *smartpick.Breakdown
	best       *smartpick.Breakdown
	candidates int
	roundAt    time.Time
	lastSwitch *SmartSwitch
}

type smartPicker struct {
	mu     sync.Mutex
	slots  map[string]*smartSlotState
	cursor int
	nextAt time.Time
	wake   chan string
	cancel context.CancelFunc
	done   chan struct{}
}

func newSmartPicker() *smartPicker {
	return &smartPicker{slots: map[string]*smartSlotState{}, wake: make(chan string, 8)}
}

func (p *smartPicker) state(id string) *smartSlotState {
	if p.slots[id] == nil {
		p.slots[id] = &smartSlotState{reason: smartpick.ReasonWaiting}
	}
	return p.slots[id]
}

// smartPurposes are the purposes in display order: the entry group, then the
// class groups a user would route to (已污染 is no purpose).
func smartPurposes() []ipaudit.ClassInfo {
	out := []ipaudit.ClassInfo{{ID: PurposeDefault, Group: "", Rule: "入口组 (MATCH 规则的目标)"}}
	for _, info := range ipaudit.Classes {
		if info.ID != ipaudit.ClassPolluted {
			out = append(out, info)
		}
	}
	return out
}

func purposeLabel(purpose string) string {
	if purpose == PurposeDefault {
		return "默认出口"
	}
	for _, info := range ipaudit.Classes {
		if string(info.ID) == purpose {
			return info.Group
		}
	}
	return ""
}

func regionLabel(region string) string {
	if region == RegionAny {
		return "不限地区"
	}
	return board.RegionNames[region]
}

// SlotID joins a purpose and a region.
func SlotID(purpose, region string) string { return purpose + ":" + region }

// parseSlotID checks a slot id: a known purpose and "any" or a two-letter region code.
func parseSlotID(id string) (purpose, region string, err error) {
	purpose, region, found := strings.Cut(strings.TrimSpace(id), ":")
	region = strings.ToUpper(region)
	if strings.EqualFold(region, RegionAny) {
		region = RegionAny
	}
	if !found || purposeLabel(purpose) == "" || (region != RegionAny && (len(region) != 2 || strings.Trim(region, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") != "")) {
		return "", "", fmt.Errorf("%w: slot %q is not <purpose>:<region>", ErrInvalid, id)
	}
	return purpose, region, nil
}

func (s *Service) smartEnabled(ctx context.Context) (map[string]bool, error) {
	raw, err := s.repository.GetMetadata(ctx, SmartPickMetadataKey)
	if errors.Is(err, store.ErrNotFound) || err == nil && strings.TrimSpace(raw) == "" {
		return map[string]bool{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load smart pick: %w", err)
	}
	var document struct {
		Slots []string `json:"slots"`
	}
	if err := json.Unmarshal([]byte(raw), &document); err != nil {
		return nil, fmt.Errorf("decode smart pick: %w", err)
	}
	out := map[string]bool{}
	for _, id := range document.Slots {
		out[id] = true
	}
	return out, nil
}

func (s *Service) saveSmartEnabled(ctx context.Context, enabled map[string]bool) error {
	ids := make([]string, 0, len(enabled))
	for id, on := range enabled {
		if on {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	raw, err := json.Marshal(map[string][]string{"slots": ids})
	if err != nil {
		return err
	}
	return s.repository.SetMetadata(ctx, SmartPickMetadataKey, string(raw))
}

// SmartPick lists every slot the running document offers, each enabled one
// with what its last round found; it runs no test.
/*
智能选配: 每个用途 × 地区槽按延迟, 网速, 纯净档打分, 连续两轮好 20% 才换, 手选钉住
.agents/notes/implemented/feature/2027-01-02-smart-pick.md
*/
func (s *Service) SmartPick(ctx context.Context) (SmartPickView, error) {
	if err := s.requireDataplane(); err != nil {
		return SmartPickView{}, err
	}
	enabled, err := s.smartEnabled(ctx)
	if err != nil {
		return SmartPickView{}, err
	}
	facts, err := s.smartFacts(ctx)
	if err != nil {
		return SmartPickView{}, err
	}
	view := SmartPickView{Weights: smartpick.DefaultWeights, SwitchMargin: smartpick.SwitchMargin,
		ConfirmRounds: smartpick.ConfirmRounds, SlotsPerRound: smartPickSlotsPerRound, Slots: []SmartSlot{}}
	seen := map[string]bool{}
	for _, info := range smartPurposes() {
		purpose := string(info.ID)
		regions := []string{RegionAny}
		if group, ok := facts.group(purpose); ok {
			regions = append(regions, facts.regions(group)...)
		} else if !slotsOf(enabled, purpose) {
			continue
		}
		for _, region := range regions {
			seen[SlotID(purpose, region)] = true
			view.Slots = append(view.Slots, s.slotView(purpose, region, enabled, facts))
		}
	}
	for id := range enabled { // enabled slots whose region left the document stay visible
		if purpose, region, err := parseSlotID(id); err == nil && !seen[id] {
			view.Slots = append(view.Slots, s.slotView(purpose, region, enabled, facts))
		}
	}
	s.smart.mu.Lock()
	if !s.smart.nextAt.IsZero() {
		next := s.smart.nextAt.UTC()
		view.NextAt = &next
	}
	s.smart.mu.Unlock()
	return view, nil
}

func slotsOf(enabled map[string]bool, purpose string) bool {
	for id := range enabled {
		if strings.HasPrefix(id, purpose+":") {
			return true
		}
	}
	return false
}

func (s *Service) slotView(purpose, region string, enabled map[string]bool, facts smartFacts) SmartSlot {
	id := SlotID(purpose, region)
	slot := SmartSlot{ID: id, Purpose: purpose, PurposeLabel: purposeLabel(purpose), Region: region,
		RegionLabel: regionLabel(region), Enabled: enabled[id], Reason: smartpick.ReasonDisabled}
	if group, ok := facts.group(purpose); ok {
		slot.Group, slot.Current = group.Name, group.Now
		_, slot.Pinned = facts.pinned[group.Name]
		slot.Candidates = len(facts.candidates(group, region))
	}
	if !slot.Enabled {
		return slot
	}
	s.smart.mu.Lock()
	defer s.smart.mu.Unlock()
	state := s.smart.state(id)
	slot.Reason, slot.Score, slot.Best, slot.LastSwitch = state.reason, state.score, state.best, state.lastSwitch
	if slot.Group == "" {
		slot.Reason = smartpick.ReasonNoGroup
	} else if slot.Pinned {
		slot.Reason = smartpick.ReasonPinned
	}
	if state.pending.Node != "" {
		pending := state.pending
		slot.Pending = &pending
	}
	if !state.roundAt.IsZero() {
		at := state.roundAt.UTC()
		slot.RoundAt = &at
	}
	return slot
}

// SetSmartSlot enables or disables one slot. Enabling a region turns the
// purpose's other regions off, since the group selects one member; either
// way the slot starts over (no challenger carried) and is evaluated now.
func (s *Service) SetSmartSlot(ctx context.Context, id string, on bool) (SmartSlot, error) {
	purpose, region, err := parseSlotID(id)
	if err != nil {
		return SmartSlot{}, err
	}
	if err := s.requireDataplane(); err != nil {
		return SmartSlot{}, err
	}
	id = SlotID(purpose, region)
	s.smart.mu.Lock()
	enabled, err := s.smartEnabled(ctx)
	if err == nil {
		for other := range enabled {
			if on && strings.HasPrefix(other, purpose+":") {
				delete(enabled, other)
				delete(s.smart.slots, other)
			}
		}
		delete(s.smart.slots, id)
		if on {
			enabled[id] = true
		} else {
			delete(enabled, id)
		}
		err = s.saveSmartEnabled(ctx, enabled)
	}
	s.smart.mu.Unlock()
	if err != nil {
		return SmartSlot{}, err
	}
	if on {
		s.wakeSmartPick(id)
	}
	return s.smartSlot(ctx, id)
}

// UnpinSmartSlot forgets the user's pick on the slot's group, so the slot
// may move again; the next evaluation (now) starts without a challenger.
func (s *Service) UnpinSmartSlot(ctx context.Context, id string) (SmartSlot, error) {
	purpose, region, err := parseSlotID(id)
	if err != nil {
		return SmartSlot{}, err
	}
	if err := s.requireDataplane(); err != nil {
		return SmartSlot{}, err
	}
	id = SlotID(purpose, region)
	facts, err := s.smartFacts(ctx)
	if err != nil {
		return SmartSlot{}, err
	}
	group, ok := facts.group(purpose)
	if !ok {
		return SmartSlot{}, fmt.Errorf("%w: the running document has no group for %q", ErrNotFound, purpose)
	}
	settings, err := s.Settings(ctx)
	if err != nil {
		return SmartSlot{}, err
	}
	if settings.ActiveProfile != "" {
		s.mu.Lock()
		err = s.repository.DeleteClientSelection(ctx, settings.ActiveProfile, group.Name)
		s.mu.Unlock()
		if err != nil {
			return SmartSlot{}, err
		}
	}
	s.smart.mu.Lock()
	delete(s.smart.slots, id)
	s.smart.mu.Unlock()
	s.wakeSmartPick(id)
	return s.smartSlot(ctx, id)
}

func (s *Service) smartSlot(ctx context.Context, id string) (SmartSlot, error) {
	purpose, region, err := parseSlotID(id)
	if err != nil {
		return SmartSlot{}, err
	}
	enabled, err := s.smartEnabled(ctx)
	if err != nil {
		return SmartSlot{}, err
	}
	facts, err := s.smartFacts(ctx)
	if err != nil {
		return SmartSlot{}, err
	}
	return s.slotView(purpose, region, enabled, facts), nil
}

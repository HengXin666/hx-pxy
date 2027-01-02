package clientprofile

import (
	"context"
	"errors"

	"github.com/HengXin666/hx-pxy/internal/clientprofile/smartpick"
	"github.com/HengXin666/hx-pxy/internal/switchclose"
)

// errSmartPinned is a user pick that landed between the round's read and its switch.
var errSmartPinned = errors.New("pinned")

// evaluateSlot scores one enabled slot and moves its group when the
// hysteresis says so. A pinned slot is scored from the data plane's last
// delays and never moved; an unpinned one gets one URL test of its group.
func (s *Service) evaluateSlot(ctx context.Context, id string, facts smartFacts) {
	purpose, region, err := parseSlotID(id)
	if err != nil {
		return
	}
	record := func(update func(*smartSlotState)) {
		s.smart.mu.Lock()
		defer s.smart.mu.Unlock()
		state := s.smart.state(id)
		state.roundAt = s.now()
		update(state)
	}
	group, ok := facts.group(purpose)
	if !ok {
		record(func(state *smartSlotState) {
			state.reason, state.pending, state.score, state.best, state.candidates = smartpick.ReasonNoGroup, smartpick.Pending{}, nil, nil, 0
		})
		return
	}
	members := facts.candidates(group, region)
	_, pinned := facts.pinned[group.Name]
	delays := map[string]int{}
	if !pinned && len(members) > 0 {
		if fresh, err := s.dataplane.GroupDelay(ctx, group.Name, defaultTestURL, autoPickTimeout); err == nil {
			delays = fresh
		}
	}
	ranked := smartpick.Rank(facts.inputs(members, delays), smartpick.DefaultWeights)
	s.smart.mu.Lock()
	state := *s.smart.state(id)
	s.smart.mu.Unlock()
	current, reason := group.Now, ""
	var decision smartpick.Decision
	var moved *SmartSwitch
	switch {
	case pinned:
		reason = smartpick.ReasonPinned
	case state.pick != "" && state.pick != current && scored(ranked, state.pick) != nil:
		// an apply put the group back on its first member; the pick was ours, not the user's
		if s.smartSelect(ctx, group.Name, state.pick) == nil {
			moved = &SmartSwitch{From: current, To: state.pick, Reason: smartpick.ReasonRestored, At: s.now().UTC()}
			current = state.pick
		}
		decision = smartpick.Decide(current, ranked, state.pending)
	default:
		decision = smartpick.Decide(current, ranked, state.pending)
	}
	if reason == "" {
		reason = decision.Reason
		if moved != nil && decision.Next == "" {
			reason = smartpick.ReasonRestored
		}
	}
	if decision.Next != "" {
		switch err := s.smartSelect(ctx, group.Name, decision.Next); {
		case err == nil:
			moved = &SmartSwitch{From: current, To: decision.Next, Reason: decision.Reason, At: s.now().UTC()}
			current = decision.Next
			s.logger.Info("smart pick moved a slot", "component", "clientprofile", "slot", id, "group", group.Name,
				"from", moved.From, "to", moved.To, "reason", moved.Reason)
		case errors.Is(err, errSmartPinned):
			reason, decision.Pending = smartpick.ReasonPinned, smartpick.Pending{}
		default:
			reason = smartpick.ReasonSwitchFailed
			s.logger.Warn("smart pick switch failed", "component", "clientprofile", "slot", id, "error", err)
		}
	}
	record(func(state *smartSlotState) {
		state.reason, state.pending, state.candidates = reason, decision.Pending, len(members)
		state.score, state.best = scored(ranked, current), nil
		if len(ranked) > 0 {
			best := ranked[0]
			state.best = &best
		}
		if reason == smartpick.ReasonPinned {
			state.pick = ""
		} else {
			state.pick = current
		}
		if moved != nil {
			state.lastSwitch = moved
		}
	})
}

// smartSelect moves a group unless the user picked a member of it in the
// meantime, then closes what the group left through the one close path.
func (s *Service) smartSelect(ctx context.Context, group, next string) error {
	s.mu.Lock()
	settings, err := s.Settings(ctx)
	if err == nil && settings.ActiveProfile != "" {
		selections, listErr := s.repository.ListClientSelections(ctx, settings.ActiveProfile)
		err = listErr
		for _, selection := range selections {
			if selection.GroupName == group {
				err = errSmartPinned
			}
		}
	}
	previous := ""
	if err == nil {
		previous, err = s.dataplane.ClientGroupNow(ctx, group)
	}
	if err == nil {
		err = s.dataplane.SelectProxy(ctx, group, next)
	}
	s.mu.Unlock()
	if err != nil {
		return err
	}
	s.closeAfterSwitch(ctx, switchclose.Switch{Group: group, Previous: previous, Next: next, Reason: switchclose.ReasonAutoPick})
	s.events.notifyGroups()
	return nil
}

func scored(ranked []smartpick.Breakdown, node string) *smartpick.Breakdown {
	for i := range ranked {
		if ranked[i].Node == node {
			found := ranked[i]
			return &found
		}
	}
	return nil
}

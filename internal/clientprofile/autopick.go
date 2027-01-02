package clientprofile

import (
	"context"
	"strings"
	"time"

	"github.com/HengXin666/hx-pxy/internal/switchclose"
)

// autoPickTimeout bounds one delay test; a dead node answers nothing, so the
// whole pick after an apply costs at most two of these per entry group.
const autoPickTimeout = 3 * time.Second

/*
pickWorkingNodes keeps a first run online. Airport subscriptions put their
nodes in a select group whose first member is often an ad line or a node
under maintenance, and Mihomo starts every select group on its first member;
a new user then sees 未连接 with nothing to tell why. After an apply, the
entry group (the target of the MATCH rule, and GLOBAL in global mode) that has
no remembered selection is checked: if its current member does not answer a
delay test, the fastest member that does is selected. The pick is not
remembered, so the next apply checks again, and a member the user picks
(SelectGroup) is remembered and never second-guessed.
新用户开箱即用: 入口组当前节点不通时自动换成最快能通的, 用户自己选过的不动
.agents/notes/implemented/feature/2026-12-30-personal-onboarding.md
*/
func (s *Service) pickWorkingNodes(ctx context.Context, remembered map[string]bool, mode Mode) {
	groups, err := s.dataplane.ClientGroups(ctx)
	if err != nil {
		return
	}
	byName := make(map[string]Group, len(groups))
	for _, group := range groups {
		byName[group.Name] = group
	}
	entry := s.matchTarget(ctx, byName)
	targets := []string{}
	if mode == ModeGlobal {
		// GLOBAL starts on DIRECT: global mode would quietly not proxy at all
		if global, ok := byName["GLOBAL"]; ok && !remembered["GLOBAL"] && global.Now == "DIRECT" && entry != "" {
			if err := s.dataplane.SelectProxy(ctx, "GLOBAL", entry); err == nil {
				s.logger.Info("global mode routed to the entry group", "component", "clientprofile", "group", entry)
				s.closeAfterSwitch(ctx, switchclose.Switch{Group: "GLOBAL", Previous: global.Now, Next: entry, Reason: switchclose.ReasonAutoPick})
			}
		}
	}
	if entry != "" {
		targets = append(targets, entry)
	}
	for _, name := range targets {
		group := byName[name]
		if remembered[name] || !strings.EqualFold(group.Type, "select") || group.Now == "" {
			continue
		}
		if delay, err := s.dataplane.ProxyDelay(ctx, group.Now, defaultTestURL, autoPickTimeout); err == nil && delay > 0 {
			continue
		}
		delays, err := s.dataplane.GroupDelay(ctx, name, defaultTestURL, autoPickTimeout)
		if err != nil {
			continue
		}
		if best := fastestAnswering(group, delays); best != "" && best != group.Now {
			if err := s.dataplane.SelectProxy(ctx, name, best); err == nil {
				s.logger.Info("entry group moved off a node that does not answer", "component", "clientprofile",
					"group", name, "from", group.Now, "to", best)
				s.closeAfterSwitch(ctx, switchclose.Switch{Group: name, Previous: group.Now, Next: best, Reason: switchclose.ReasonAutoPick})
			}
		}
	}
}

// matchTarget is the group the MATCH rule sends unmatched traffic to; empty
// when the rules end in a built-in policy or the dataplane cannot say.
func (s *Service) matchTarget(ctx context.Context, groups map[string]Group) string {
	rules, err := s.dataplane.ClientRules(ctx)
	if err != nil {
		return ""
	}
	for index := len(rules) - 1; index >= 0; index-- {
		if strings.EqualFold(rules[index].Type, "match") {
			if _, isGroup := groups[rules[index].Proxy]; isGroup {
				return rules[index].Proxy
			}
			return ""
		}
	}
	return ""
}

// fastestAnswering is the member with the lowest positive delay, in member
// order on a tie; DIRECT and REJECT are never picked, since the point is to
// reach the proxy.
func fastestAnswering(group Group, delays map[string]int) string {
	best, bestDelay := "", 0
	for _, member := range group.All {
		if member.Name == "DIRECT" || member.Name == "REJECT" || member.Name == "REJECT-DROP" {
			continue
		}
		delay := delays[member.Name]
		if delay > 0 && (best == "" || delay < bestDelay) {
			best, bestDelay = member.Name, delay
		}
	}
	return best
}

// restoreSelections selects the remembered member of each group of the
// profile (empty reads the active one), then moves an entry group nobody
// chose off a node that does not answer (autopick.go).
func (s *Service) restoreSelections(ctx context.Context, profileID string) {
	settings, err := s.Settings(ctx)
	if err != nil {
		return
	}
	if profileID == "" {
		profileID = settings.ActiveProfile
	}
	if profileID == "" {
		return
	}
	selections, err := s.repository.ListClientSelections(ctx, profileID)
	if err != nil {
		s.logger.Warn("load client selections failed", "component", "clientprofile", "error", err)
		return
	}
	remembered := make(map[string]bool, len(selections))
	for _, selection := range selections {
		// A group or member the new document no longer has is skipped. A
		// restore to the member the group is already on closes nothing; one
		// to a different member is a switch (#254). A group whose member
		// cannot be read is restored without closing.
		previous, readErr := s.dataplane.ClientGroupNow(ctx, selection.GroupName)
		if s.dataplane.SelectProxy(ctx, selection.GroupName, selection.Now) == nil {
			remembered[selection.GroupName] = true
			if readErr == nil {
				s.closeAfterSwitch(ctx, switchclose.Switch{Group: selection.GroupName, Previous: previous, Next: selection.Now, Reason: switchclose.ReasonRestore})
			}
		}
	}
	s.pickWorkingNodes(ctx, remembered, settings.Mode)
}

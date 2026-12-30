package clientprofile

import (
	"context"

	"github.com/HengXin666/hx-pxy/internal/clientprofile/usage"
)

// UsageGroup is a proxy group on the 用量 page: its traffic in the window and live, its member health and
// what it has selected.
type UsageGroup struct {
	usage.FlowView
	Type   string       `json:"type"`
	Now    string       `json:"now"`
	Icon   string       `json:"icon"`
	Hidden bool         `json:"hidden"`
	Health usage.Health `json:"health"`
}

// UsageView is GET /usage (CLIENT_API §3.4.2): who used which group and node over a window.
type UsageView struct {
	usage.View
	Groups []UsageGroup `json:"groups"`
}

// Usage samples the connections (sharing the traffic sampler's cache) and joins the ledger with the groups.
/*
用量在已有的流量采样里折叠进内存有界桶, 按请求附组健康
.agents/notes/implemented/feature/2026-12-29-client-usage-ledger.md
*/
func (s *Service) Usage(ctx context.Context, window usage.Window) (UsageView, error) {
	if _, _, err := s.sample(ctx); err != nil {
		return UsageView{}, err
	}
	groups, err := s.Groups(ctx)
	if err != nil {
		return UsageView{}, err
	}
	view := s.usage.View(s.now(), window)
	return UsageView{View: view, Groups: joinGroups(groups, view.Groups, len(view.Series))}, nil
}

// joinGroups lists the groups in config order with their traffic; a group only the traffic knows (one a
// listener compiled in) follows them.
func joinGroups(groups []Group, flows []usage.FlowView, points int) []UsageGroup {
	byName := make(map[string]usage.FlowView, len(flows))
	for _, flow := range flows {
		byName[flow.Name] = flow
	}
	out := make([]UsageGroup, 0, len(groups)+len(flows))
	for _, group := range groups {
		members := make([]usage.Member, len(group.All))
		for index, member := range group.All {
			members[index] = usage.Member{Delay: member.Delay, Alive: member.Alive}
		}
		flow, known := byName[group.Name]
		if !known {
			flow = usage.FlowView{Name: group.Name, Consumers: []string{}, Recent: []string{}, Usage: usage.Usage{Spark: make([]int64, points)}}
		}
		delete(byName, group.Name)
		out = append(out, UsageGroup{
			FlowView: flow, Type: group.Type, Now: group.Now, Icon: group.Icon,
			Hidden: group.Hidden || group.UserHidden, Health: usage.GroupHealth(members),
		})
	}
	for _, flow := range flows {
		if _, left := byName[flow.Name]; left {
			out = append(out, UsageGroup{FlowView: flow, Health: usage.GroupHealth(nil)})
		}
	}
	return out
}

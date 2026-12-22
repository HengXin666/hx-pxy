package clientprofile

import "strings"

// 代理页的大组 (几千个成员) 不再整组下发: 摘要只带每组的规模与可用数,
// 成员按页取 (CLIENT_API §3.3.2). 纯函数, 输入是 Groups 的结果.

// GroupSummary is one group without its member list. Alive counts members
// tested reachable (alive with a delay), Dead the ones a test marked down;
// the rest are untested.
type GroupSummary struct {
	Name       string       `json:"name"`
	Type       string       `json:"type"`
	Now        string       `json:"now"`
	Hidden     bool         `json:"hidden"`
	UserHidden bool         `json:"userHidden"`
	Icon       string       `json:"icon"`
	Size       int          `json:"size"`
	Alive      int          `json:"alive"`
	Dead       int          `json:"dead"`
	Current    *GroupMember `json:"current,omitempty"`
}

// MemberQuery pages one group's members. State is "", "alive" or "dead".
type MemberQuery struct {
	Search string
	State  string
	Offset int
	Limit  int
}

// MemberPage is one page of members; Total is the size of the filtered set.
type MemberPage struct {
	Items  []GroupMember `json:"items"`
	Total  int           `json:"total"`
	Offset int           `json:"offset"`
	Limit  int           `json:"limit"`
}

func memberAlive(member GroupMember) bool { return member.Alive && member.Delay > 0 }

// SummarizeGroups drops the member lists, keeping counts and the current member.
func SummarizeGroups(groups []Group) []GroupSummary {
	out := make([]GroupSummary, 0, len(groups))
	for _, group := range groups {
		summary := GroupSummary{
			Name: group.Name, Type: group.Type, Now: group.Now, Hidden: group.Hidden,
			UserHidden: group.UserHidden, Icon: group.Icon, Size: len(group.All),
		}
		for index, member := range group.All {
			switch {
			case memberAlive(member):
				summary.Alive++
			case !member.Alive:
				summary.Dead++
			}
			if member.Name == group.Now && summary.Current == nil {
				summary.Current = &group.All[index]
			}
		}
		out = append(out, summary)
	}
	return out
}

// PageMembers filters a group's members in config order and cuts one page.
// Search is a case-insensitive substring of the name or the type.
func PageMembers(group Group, query MemberQuery) MemberPage {
	needle := strings.ToLower(strings.TrimSpace(query.Search))
	matched := make([]GroupMember, 0, len(group.All))
	for _, member := range group.All {
		if needle != "" && !strings.Contains(strings.ToLower(member.Name), needle) &&
			!strings.Contains(strings.ToLower(member.Type), needle) {
			continue
		}
		if query.State == "alive" && !memberAlive(member) || query.State == "dead" && member.Alive {
			continue
		}
		matched = append(matched, member)
	}
	page := MemberPage{Items: []GroupMember{}, Total: len(matched), Offset: query.Offset, Limit: query.Limit}
	if query.Offset < len(matched) {
		end := min(len(matched), query.Offset+query.Limit)
		page.Items = matched[query.Offset:end]
	}
	return page
}

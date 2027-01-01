// Package groupsdelta is the groups.delta event of the client event stream
// (CLIENT_API §4): the group types, the diff between two lists and how a
// consumer applies it. Pure functions with no dependencies, so the Qt client's
// mock daemon sends exactly what hx-pxyd sends.
package groupsdelta

// Group is one proxy group as GET /groups lists it.
type Group struct {
	Name   string `json:"name"`
	Type   string `json:"type"`
	Now    string `json:"now"`
	Hidden bool   `json:"hidden"` // the config's own `hidden: true`
	// UserHidden: hidden on the 代理 page by the user for the active profile (clientprofile/group_edit.go)
	UserHidden bool          `json:"userHidden"`
	Icon       string        `json:"icon"`
	All        []GroupMember `json:"all"`
}

/*
客户端文档写显式 GLOBAL: 订阅组, 出口组 (整组), 订阅节点; 不放服务端 hx-node 与占位节点
.agents/notes/implemented/feature/2027-01-01-client-global-slim.md
*/
type GroupMember struct {
	Name  string `json:"name"`
	Type  string `json:"type"`
	UDP   bool   `json:"udp"`
	Delay int    `json:"delay"`
	Alive bool   `json:"alive"`
	// Origin is where the member comes from: builtin (DIRECT, REJECT), group (a profile group), egress (a
	// group or node of hx-pxy's own egress groups) or proxy (a node of the subscription)
	Origin string `json:"origin,omitempty"`
	// Region is the ISO 3166 code the name reads as (board.RegionOf), empty when it says nothing
	Region string `json:"region,omitempty"`
	// Placeholder marks a subscription's info entry (剩余流量, 套餐到期) that is no node to pick or test
	Placeholder bool `json:"placeholder,omitempty"`
	// Tested is when the last delay was measured (Unix seconds, 0 never). Not sent: the 节点 board
	// reads it from GET /fleet/nodes, and seven thousand members times every group would swell each event.
	Tested int64 `json:"-"`
}

// Snapshot opens a groups.delta stream: the whole list at Version.
type Snapshot struct {
	Version uint64  `json:"version"`
	Groups  []Group `json:"groups"`
}

// Delta turns the list at From into the list at Version. Order is
// every group name in order and is set only when the set of groups or
// their order changed; a group missing from it is gone.
type Delta struct {
	From    uint64   `json:"from"`
	Version uint64   `json:"version"`
	Order   []string `json:"order,omitempty"`
	Changes []Change `json:"groups"`
}

// Change is one new or changed group. Head carries the fields besides
// the members when any of them changed (always for a new group). All
// replaces the member list when names or their order changed (always for a
// new group); otherwise Members lists the members whose values changed.
type Change struct {
	Name    string         `json:"name"`
	Head    *Head          `json:"head,omitempty"`
	All     *[]GroupMember `json:"all,omitempty"`
	Members []GroupMember  `json:"members,omitempty"`
}

// Head is a group without its name and members.
type Head struct {
	Type       string `json:"type"`
	Now        string `json:"now"`
	Hidden     bool   `json:"hidden"`
	UserHidden bool   `json:"userHidden"`
	Icon       string `json:"icon"`
}

func headOf(group Group) Head {
	return Head{Type: group.Type, Now: group.Now, Hidden: group.Hidden, UserHidden: group.UserHidden, Icon: group.Icon}
}

/**
 * 组的增量: 只带变化的组和成员, 组的集合或顺序变了才带 order
 * .agents/notes/implemented/feature/2026-12-28-groups-delta-stream.md
 */
func Diff(prev, next []Group) (changes []Change, order []string) {
	before := make(map[string]Group, len(prev))
	for _, group := range prev {
		before[group.Name] = group
	}
	sameOrder := len(prev) == len(next)
	for index, group := range next {
		if sameOrder && prev[index].Name != group.Name {
			sameOrder = false
		}
		old, known := before[group.Name]
		change := Change{Name: group.Name}
		if head := headOf(group); !known || head != headOf(old) {
			change.Head = &head
		}
		if !known || !sameMemberNames(old.All, group.All) {
			all := append([]GroupMember{}, group.All...)
			change.All = &all
		} else {
			for i, member := range group.All {
				if member != old.All[i] {
					change.Members = append(change.Members, member)
				}
			}
		}
		if change.Head != nil || change.All != nil || len(change.Members) > 0 {
			changes = append(changes, change)
		}
	}
	if !sameOrder {
		order = make([]string, len(next))
		for index, group := range next {
			order[index] = group.Name
		}
	}
	return changes, order
}

func sameMemberNames(a, b []GroupMember) bool {
	if len(a) != len(b) {
		return false
	}
	for index := range a {
		if a[index].Name != b[index].Name {
			return false
		}
	}
	return true
}

// Apply is what a consumer does with a delta: prev at From
// becomes the list at Version. It never modifies prev.
func Apply(prev []Group, delta Delta) []Group {
	byName := make(map[string]Group, len(prev))
	names := make([]string, 0, len(prev))
	for _, group := range prev {
		byName[group.Name] = group
		names = append(names, group.Name)
	}
	if delta.Order != nil {
		names = delta.Order
	}
	for _, change := range delta.Changes {
		group, known := byName[change.Name]
		if !known {
			group = Group{Name: change.Name}
		}
		if change.Head != nil {
			head := *change.Head
			group.Type, group.Now, group.Hidden, group.UserHidden, group.Icon = head.Type, head.Now, head.Hidden, head.UserHidden, head.Icon
		}
		if change.All != nil {
			group.All = append([]GroupMember{}, (*change.All)...)
		} else if len(change.Members) > 0 {
			index := make(map[string]int, len(group.All))
			for i, member := range group.All {
				index[member.Name] = i
			}
			group.All = append([]GroupMember{}, group.All...)
			for _, member := range change.Members {
				if i, ok := index[member.Name]; ok {
					group.All[i] = member
				}
			}
		}
		byName[change.Name] = group
	}
	out := make([]Group, 0, len(names))
	for _, name := range names {
		if group, ok := byName[name]; ok {
			out = append(out, group)
		}
	}
	return out
}

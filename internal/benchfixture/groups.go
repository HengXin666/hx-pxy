package benchfixture

import (
	"strings"
	"time"

	"github.com/HengXin666/hx-pxy/internal/clientprofile/groupsdelta"
)

// GroupList is the list GET /groups answers for Proxies(version): the 17
// groups, then GLOBAL, each member with its last delay.
func GroupList(version int) []groupsdelta.Group {
	moved := version % Nodes
	last, _ := time.Parse(time.RFC3339Nano, history(0, 0)[History-1].Time)
	tested := last.Unix()
	member := func(name string, index int) groupsdelta.GroupMember {
		if index < 0 { // a group: Mihomo's runtime type, lower case
			kind := "selector"
			if name == GroupNames()[1] {
				kind = "urltest"
			}
			return groupsdelta.GroupMember{Name: name, Type: kind, Alive: true}
		}
		delay := 40 + (index*31)%400
		if index == moved {
			delay = 1000 + version
		}
		kind := map[string]string{"vless": "vless", "trojan": "trojan", "ss": "shadowsocks", "vmess": "vmess"}[nodeType(index)]
		return groupsdelta.GroupMember{Name: name, Type: kind, UDP: true, Delay: delay, Alive: true, Tested: tested}
	}
	index := make(map[string]int, Nodes)
	for i := range Nodes {
		index[NodeName(i)] = i
	}
	build := func(name, kind string, members []string) groupsdelta.Group {
		group := groupsdelta.Group{Name: name, Type: kind, Now: members[0], All: make([]groupsdelta.GroupMember, 0, len(members))}
		for _, name := range members {
			at, isNode := index[name]
			if !isNode {
				at = -1
			}
			group.All = append(group.All, member(name, at))
		}
		return group
	}
	names := GroupNames()
	out := make([]groupsdelta.Group, 0, Groups+1)
	for i, members := range groupMembers() {
		kind := "select"
		if i == 1 {
			kind = "url-test"
		}
		out = append(out, build(names[i], kind, members))
	}
	global := build("GLOBAL", "select", append(append([]string{"DIRECT", "REJECT"}, names...), groupMembers()[1]...))
	global.Now = names[0]
	for i := range global.All[:2] {
		global.All[i].Type, global.All[i].UDP = strings.ToLower([]string{"Direct", "Reject"}[i]), true
	}
	return append(out, global)
}

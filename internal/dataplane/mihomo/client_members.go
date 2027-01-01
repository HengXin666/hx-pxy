package mihomo

import (
	"strings"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
	"github.com/HengXin666/hx-pxy/internal/clientprofile/board"
)

// annotateMembers fills each member's origin, region and placeholder flag
// (CLIENT_API §3.3), so a client shows where a node comes from and never
// offers an info entry as a choice.
func annotateMembers(groups []clientprofile.Group, profileGroups, egressGroups []string) []clientprofile.Group {
	kind := map[string]string{"GLOBAL": "group"}
	for _, name := range profileGroups {
		kind[name] = "group"
	}
	for _, name := range egressGroups {
		kind[name] = "egress"
	}
	regions := map[string]string{}
	for gi := range groups {
		for mi := range groups[gi].All {
			member := &groups[gi].All[mi]
			switch {
			case kind[member.Name] != "":
				member.Origin = kind[member.Name]
			case member.Type == "direct" || member.Type == "reject" || member.Type == "pass" || member.Type == "compatible":
				member.Origin = "builtin"
			case strings.HasPrefix(member.Name, "hx-node-"):
				member.Origin = "egress"
			default:
				member.Origin = "proxy"
				member.Placeholder = clientprofile.PlaceholderNode(member.Name)
				region, known := regions[member.Name]
				if !known {
					region = board.RegionOf(member.Name)
					regions[member.Name] = region
				}
				member.Region = region
			}
		}
	}
	return groups
}

package clientprofile

import (
	"fmt"
	"testing"
)

func bigGroup(size int) Group {
	group := Group{Name: "hx-probe", Type: "select", Now: "n-7"}
	for index := 0; index < size; index++ {
		member := GroupMember{Name: fmt.Sprintf("n-%d", index), Type: "socks5"}
		switch index % 3 {
		case 0: // tested reachable
			member.Alive, member.Delay = true, 100+index
		case 1: // tested down
		case 2: // untested
			member.Alive = true
		}
		group.All = append(group.All, member)
	}
	return group
}

func TestSummarizeGroupsCountsWithoutMembers(t *testing.T) {
	summaries := SummarizeGroups([]Group{bigGroup(6000), {Name: "empty", Type: "select"}})
	got := summaries[0]
	if got.Size != 6000 || got.Alive != 2000 || got.Dead != 2000 {
		t.Fatalf("summary = %+v", got)
	}
	if got.Current == nil || got.Current.Name != "n-7" {
		t.Fatalf("current = %+v", got.Current)
	}
	if summaries[1].Size != 0 || summaries[1].Current != nil {
		t.Fatalf("empty summary = %+v", summaries[1])
	}
}

func TestPageMembersFiltersAndCuts(t *testing.T) {
	group := bigGroup(6000)
	page := PageMembers(group, MemberQuery{Offset: 5990, Limit: 50})
	if page.Total != 6000 || len(page.Items) != 10 || page.Items[0].Name != "n-5990" {
		t.Fatalf("tail page = total %d len %d", page.Total, len(page.Items))
	}
	alive := PageMembers(group, MemberQuery{State: "alive", Limit: 3})
	if alive.Total != 2000 || alive.Items[1].Name != "n-3" {
		t.Fatalf("alive = %+v", alive)
	}
	dead := PageMembers(group, MemberQuery{State: "dead", Limit: 1})
	if dead.Total != 2000 || dead.Items[0].Name != "n-1" {
		t.Fatalf("dead = %+v", dead)
	}
	search := PageMembers(group, MemberQuery{Search: "N-599", Limit: 100})
	if search.Total != 11 { // n-599, n-5990..n-5999
		t.Fatalf("search total = %d", search.Total)
	}
	past := PageMembers(group, MemberQuery{Offset: 7000, Limit: 10})
	if past.Items == nil || len(past.Items) != 0 {
		t.Fatalf("past end = %+v", past.Items)
	}
}

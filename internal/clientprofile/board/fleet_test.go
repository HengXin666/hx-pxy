package board

import (
	"reflect"
	"testing"
	"time"

	"github.com/HengXin666/hx-pxy/internal/benchfixture"
	"github.com/HengXin666/hx-pxy/internal/clientprofile/groupsdelta"
	"github.com/HengXin666/hx-pxy/internal/clientprofile/usage"
)

func TestRegionOfReadsFlagsWordsAndCodes(t *testing.T) {
	cases := map[string]string{
		"🇭🇰 香港 01":           "HK",
		"🇬🇧 London":          "GB",
		"日本东京 IEPL":          "JP",
		"US-LAX-01 | x2":     "US",
		"新加坡 狮城 03":          "SG",
		"Invite your friend": "",
		"剩余流量：12 GB":         "",
		"Hong Kong 05":       "HK",
	}
	for name, want := range cases {
		if got := RegionOf(name); got != want {
			t.Errorf("RegionOf(%q) = %q, want %q", name, got, want)
		}
	}
}

type input struct {
	Groups   []groupsdelta.Group
	Disabled []string
	Joins
}

func (in input) nodes() []Node { return Join(Build(in.Groups, in.Disabled), in.Joins) }

func board() input {
	tested := time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC).Unix()
	return input{
		Groups: []groupsdelta.Group{
			{Name: "节点选择", Type: "select", All: []groupsdelta.GroupMember{
				{Name: "自动", Type: "urltest", Alive: true},
				{Name: "🇭🇰 HK 01", Type: "vless", Alive: true, Delay: 80, Tested: tested},
				{Name: "🇯🇵 JP 01", Type: "trojan", Alive: false},
				{Name: "DIRECT", Type: "direct", Alive: true},
			}},
			{Name: "自动", Type: "url-test", All: []groupsdelta.GroupMember{
				{Name: "🇭🇰 HK 01", Type: "vless", Alive: true, Delay: 80, Tested: tested},
				{Name: "US 02", Type: "ss", Alive: true},
			}},
			{Name: "GLOBAL", Type: "select", All: []groupsdelta.GroupMember{{Name: "节点选择"}, {Name: "🇭🇰 HK 01", Type: "vless", Alive: true}}},
		},
		Joins: Joins{Usage: map[string]usage.FlowView{"🇭🇰 HK 01": {Name: "🇭🇰 HK 01", Usage: usage.Usage{Connections: 3, Bytes: usage.Counter{Down: 900}},
			Consumers: []string{"app:firefox"}, Recent: []string{"app:firefox", "app:code"}}},
			IP:   map[string]IP{"US 02": {Grade: "A", Type: "residential", Tags: []string{"ai-clean"}}},
			Tags: map[string][]string{"🇯🇵 JP 01": {"备用"}}},
		Disabled: []string{"🇯🇵 JP 09"},
	}
}

func TestBuildListsEachLeafOnceWithItsJoins(t *testing.T) {
	nodes := board().nodes()
	names := []string{}
	for _, node := range nodes {
		names = append(names, node.Name)
	}
	if want := []string{"🇭🇰 HK 01", "🇯🇵 JP 01", "US 02", "🇯🇵 JP 09"}; !reflect.DeepEqual(names, want) {
		t.Fatalf("nodes %v, want %v (groups, builtins and GLOBAL left out; disabled last)", names, want)
	}
	hk := nodes[0]
	if hk.State != StateAlive || hk.GroupCount != 2 || !reflect.DeepEqual(hk.Groups, []string{"节点选择", "自动"}) || hk.Region != "HK" {
		t.Fatalf("hk row %+v", hk)
	}
	if hk.TestedAt == nil || hk.TestedAt.Hour() != 9 || hk.Connections != 3 || !reflect.DeepEqual(hk.Recent, []string{"app:firefox", "app:code"}) {
		t.Fatalf("hk joins %+v", hk)
	}
	if nodes[1].State != StateDead || !reflect.DeepEqual(nodes[1].Tags, []string{"备用"}) {
		t.Fatalf("jp row %+v", nodes[1])
	}
	if nodes[2].State != StateUntested || nodes[2].IP == nil || nodes[2].IP.Grade != "A" || nodes[2].Region != "US" {
		t.Fatalf("us row %+v", nodes[2])
	}
	if nodes[3].State != StateDisabled || nodes[3].GroupCount != 0 {
		t.Fatalf("disabled row %+v", nodes[3])
	}
}

func TestFilterAndPageByEveryField(t *testing.T) {
	nodes := board().nodes()
	cases := []struct {
		query Query
		want  []string
	}{
		{Query{Region: "jp"}, []string{"🇯🇵 JP 01", "🇯🇵 JP 09"}},
		{Query{State: StateDead}, []string{"🇯🇵 JP 01"}},
		{Query{Tag: "ai-clean"}, []string{"US 02"}},
		{Query{Tag: "备用"}, []string{"🇯🇵 JP 01"}},
		{Query{Group: "自动"}, []string{"🇭🇰 HK 01", "US 02"}},
		{Query{Consumer: "app:code"}, []string{"🇭🇰 HK 01"}},
		{Query{InUse: true}, []string{"🇭🇰 HK 01"}},
		{Query{Q: "trojan"}, []string{"🇯🇵 JP 01"}},
		{Query{Sort: "delay"}, []string{"🇭🇰 HK 01", "US 02", "🇯🇵 JP 01", "🇯🇵 JP 09"}},
		{Query{}, []string{"🇭🇰 HK 01", "🇯🇵 JP 01", "US 02", "🇯🇵 JP 09"}}, // default: in use now first, the rest in profile order
	}
	for _, c := range cases {
		got := []string{}
		for _, node := range Filter(nodes, c.query) {
			got = append(got, node.Name)
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%+v: got %v, want %v", c.query, got, c.want)
		}
	}
	page := Paginate(nodes, Query{}, 1, 2)
	if page.Total != 4 || page.Matched != 4 || len(page.Items) != 2 || page.Items[0].Name != "🇯🇵 JP 01" {
		t.Fatalf("page %+v", page)
	}
	if page.Facets.InUse != 1 || page.Facets.Regions[0] != (Facet{Key: "JP", Label: "日本", Count: 2}) {
		t.Fatalf("facets %+v", page.Facets)
	}
	if empty := Paginate(nodes, Query{}, 10, 2); len(empty.Items) != 0 || empty.Items == nil {
		t.Fatalf("past the end %+v", empty)
	}
	names, truncated := Names(nodes, Query{Region: "JP"})
	if truncated || !reflect.DeepEqual(names, []string{"🇯🇵 JP 01", "🇯🇵 JP 09"}) {
		t.Fatalf("names %v %v", names, truncated)
	}
}

// BenchmarkJoin is a request while the group list is unchanged: the board is cached, only joined.
func BenchmarkJoin(b *testing.B) {
	board := Build(benchfixture.GroupList(1), nil)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		page := Paginate(Join(board, Joins{}), Query{Region: "JP", Sort: "delay"}, 0, 100)
		if page.Total != benchfixture.Nodes {
			b.Fatalf("total %d", page.Total)
		}
	}
}

// BenchmarkBoard is one GET /board/nodes on the owner's shape (6739 nodes in 17 groups): build, filter, page.
func BenchmarkBoard(b *testing.B) {
	groups := benchfixture.GroupList(1)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		nodes := Join(Build(groups, nil), Joins{})
		page := Paginate(nodes, Query{Region: "JP", Sort: "delay"}, 0, 100)
		if page.Total != benchfixture.Nodes {
			b.Fatalf("total %d", page.Total)
		}
	}
}

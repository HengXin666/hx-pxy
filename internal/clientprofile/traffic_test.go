package clientprofile

import "testing"

func TestConnectionClass(t *testing.T) {
	for chains, want := range map[string]string{
		"":               ClassDirect,
		"DIRECT":         ClassDirect,
		"DIRECT,节点选择":    ClassDirect,
		"REJECT,广告":      ClassReject,
		"REJECT-DROP":    ClassReject,
		"🇯🇵日本03,自动,节点选择": ClassProxy,
	} {
		var list []string
		if chains != "" {
			list = splitComma(chains)
		}
		if got := ConnectionClass(list); got != want {
			t.Fatalf("ConnectionClass(%q) = %s, want %s", chains, got, want)
		}
	}
}

func splitComma(text string) []string {
	var out []string
	start := 0
	for index := 0; index <= len(text); index++ {
		if index == len(text) || text[index] == ',' {
			out = append(out, text[start:index])
			start = index + 1
		}
	}
	return out
}

func TestSplitTraffic(t *testing.T) {
	items := []Connection{
		{Chains: []string{"DIRECT"}, UpSpeed: 10, DownSpeed: 100},
		{Chains: []string{"DIRECT", "国内"}, UpSpeed: 5, DownSpeed: 50},
		{Chains: []string{"日本03", "节点选择"}, UpSpeed: 200, DownSpeed: 4000},
		{Chains: []string{"日本03", "节点选择"}, UpSpeed: 1, DownSpeed: 1},
		{Chains: []string{"美国01", "流媒体"}, UpSpeed: 0, DownSpeed: 900},
		{Chains: []string{"REJECT", "广告"}, UpSpeed: 3, DownSpeed: 0},
		{Chains: []string{"香港"}, UpSpeed: 0, DownSpeed: 0},
	}
	got := splitTraffic(Traffic{Up: 300, Down: 6000}, items)
	if got.Up != 300 || got.Down != 6000 {
		t.Fatalf("totals changed: %+v", got)
	}
	if got.Direct != (Rate{15, 150}) || got.Proxy != (Rate{201, 4901}) || got.Reject != (Rate{3, 0}) {
		t.Fatalf("split = direct %+v proxy %+v reject %+v", got.Direct, got.Proxy, got.Reject)
	}
	want := []TrafficEntry{
		{Node: "日本03", Group: "节点选择", Class: ClassProxy, Up: 201, Down: 4001},
		{Node: "美国01", Group: "流媒体", Class: ClassProxy, Down: 900},
		{Node: "DIRECT", Group: "DIRECT", Class: ClassDirect, Up: 10, Down: 100},
		{Node: "DIRECT", Group: "国内", Class: ClassDirect, Up: 5, Down: 50},
		{Node: "REJECT", Group: "广告", Class: ClassReject, Up: 3},
	}
	if len(got.Top) != len(want) {
		t.Fatalf("top = %+v", got.Top)
	}
	for index := range want {
		if got.Top[index] != want[index] {
			t.Fatalf("top[%d] = %+v, want %+v", index, got.Top[index], want[index])
		}
	}
	if empty := splitTraffic(Traffic{}, nil); empty.Top == nil {
		t.Fatal("top must be an empty list, not null")
	}
}

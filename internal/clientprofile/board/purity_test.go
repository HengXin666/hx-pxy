package board

import (
	"reflect"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/clientprofile/groupsdelta"
)

// audited is a board whose names say one region while the audit located the exits elsewhere
func audited() []Node {
	groups := []groupsdelta.Group{{Name: "节点选择", Type: "select", All: []groupsdelta.GroupMember{
		{Name: "🇭🇰 HK 01", Type: "vless", Alive: true},
		{Name: "🇭🇰 HK 02", Type: "vless", Alive: true},
		{Name: "🇺🇸 US 01", Type: "ss", Alive: true},
		{Name: "🇺🇸 US 02", Type: "ss", Alive: true},
		{Name: "SG 01", Type: "trojan", Alive: true},
	}}}
	return Join(Build(groups, nil), Joins{IP: map[string]IP{
		"🇭🇰 HK 01": {Grade: "A", Type: "residential", Origin: "native", Country: "jp", Band: "native-residential"},
		"🇭🇰 HK 02": {Grade: "C", Type: "datacenter", Origin: "broadcast", Country: "US", Band: "fair"},
		"🇺🇸 US 01": {Grade: "D", Type: "datacenter", Country: "US", Band: "polluted"},
		"🇺🇸 US 02": {Grade: "unknown", Type: "unknown", Band: "unknown"},
	}})
}

func TestFilterByAuditFields(t *testing.T) {
	nodes := audited()
	cases := []struct {
		q    Query
		want []string
	}{
		{Query{ExitCountry: "JP"}, []string{"🇭🇰 HK 01"}},
		{Query{ExitCountry: "us"}, []string{"🇭🇰 HK 02", "🇺🇸 US 01"}},
		{Query{ExitCountry: "-"}, []string{"🇺🇸 US 02", "SG 01"}},
		{Query{Region: "HK", ExitCountry: "US"}, []string{"🇭🇰 HK 02"}},
		{Query{Band: "native-residential"}, []string{"🇭🇰 HK 01"}},
		{Query{Band: "clean"}, nil},
		{Query{Band: "unknown"}, []string{"🇺🇸 US 02", "SG 01"}},
		{Query{Grade: "a"}, []string{"🇭🇰 HK 01"}},
		{Query{Grade: "unknown"}, []string{"🇺🇸 US 02", "SG 01"}},
		{Query{Grade: "D", Band: "polluted", ExitCountry: "US"}, []string{"🇺🇸 US 01"}},
	}
	for _, c := range cases {
		var got []string
		for _, node := range Filter(nodes, c.q) {
			got = append(got, node.Name)
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%+v = %v, want %v", c.q, got, c.want)
		}
	}
}

func TestAuditFacetsAndNodeFields(t *testing.T) {
	nodes := audited()
	if nodes[0].ExitCountry != "JP" || nodes[0].Band != "native-residential" || nodes[4].Band != BandUnknown || nodes[4].ExitCountry != "" {
		t.Fatalf("nodes %+v", nodes)
	}
	facets := Count(nodes)
	if want := []Facet{{Key: "-", Label: "未知", Count: 2}, {Key: "US", Label: "美国", Count: 2}, {Key: "JP", Label: "日本", Count: 1}}; !reflect.DeepEqual(facets.ExitCountries, want) {
		t.Errorf("countries %+v", facets.ExitCountries)
	}
	if want := []Facet{{Key: "native-residential", Label: "原生住宅", Count: 1}, {Key: "fair", Label: "一般", Count: 1},
		{Key: "polluted", Label: "已污染", Count: 1}, {Key: "unknown", Label: "未知", Count: 2}}; !reflect.DeepEqual(facets.Bands, want) {
		t.Errorf("bands %+v", facets.Bands)
	}
	if want := []Facet{{Key: "A", Label: "A", Count: 1}, {Key: "C", Label: "C", Count: 1}, {Key: "D", Label: "D", Count: 1},
		{Key: "unknown", Label: "未评级", Count: 2}}; !reflect.DeepEqual(facets.Grades, want) {
		t.Errorf("grades %+v", facets.Grades)
	}
}

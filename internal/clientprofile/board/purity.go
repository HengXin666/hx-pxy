package board

import (
	"strings"

	"github.com/HengXin666/hx-pxy/internal/ipaudit"
)

// BandUnknown is the band of a node without an audit or a grade
const BandUnknown = string(ipaudit.BandUnknown)

// gradeOrder is the grade facets' order; unknown last
var gradeOrder = []string{"A", "B", "C", "D", "F", "unknown"}

// matchesAudit checks the filters read from the IP audit: exit country, band and grade
/*
纯净档与出口国家: 看板按验货定位的出口国家, 纯净档和等级筛选, 不看节点名
.agents/notes/implemented/feature/2027-01-02-purity-bands.md
*/
func (q Query) matchesAudit(node *Node) bool {
	if q.ExitCountry != "" {
		want := strings.ToUpper(q.ExitCountry)
		if !(want == "-" && node.ExitCountry == "") && node.ExitCountry != want {
			return false
		}
	}
	if q.Band != "" && node.Band != strings.ToLower(q.Band) {
		return false
	}
	if q.Grade != "" && gradeOf(node) != normalGrade(q.Grade) {
		return false
	}
	return true
}

func gradeOf(node *Node) string {
	if node.IP == nil || node.IP.Grade == "" {
		return "unknown"
	}
	return normalGrade(node.IP.Grade)
}

func normalGrade(grade string) string {
	if strings.EqualFold(grade, "unknown") {
		return "unknown"
	}
	return strings.ToUpper(grade)
}

// countAudit tallies the exit country, band and grade facets; bands and grades keep their fixed order and
// leave out values no node has
func countAudit(all []Node) (countries, bands, grades []Facet) {
	countryCounts, bandCounts, gradeCounts := map[string]int{}, map[string]int{}, map[string]int{}
	for i := range all {
		node := &all[i]
		country := node.ExitCountry
		if country == "" {
			country = "-"
		}
		countryCounts[country]++
		band := node.Band
		if band == "" {
			band = BandUnknown
		}
		bandCounts[band]++
		gradeCounts[gradeOf(node)]++
	}
	countries = ranked(countryCounts, func(key string) string {
		if key == "-" {
			return "未知"
		}
		return RegionNames[key]
	})
	bands = []Facet{}
	for _, info := range ipaudit.Bands {
		if count := bandCounts[string(info.ID)]; count > 0 {
			bands = append(bands, Facet{Key: string(info.ID), Label: info.Label, Count: count})
		}
	}
	grades = []Facet{}
	for _, grade := range gradeOrder {
		if count := gradeCounts[grade]; count > 0 {
			label := grade
			if grade == "unknown" {
				label = "未评级"
			}
			grades = append(grades, Facet{Key: grade, Label: label, Count: count})
		}
	}
	return countries, bands, grades
}

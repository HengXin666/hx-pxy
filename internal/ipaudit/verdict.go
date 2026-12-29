package ipaudit

import (
	"fmt"
	"sort"
	"strings"
)

// Quality bands and the rule for the top grade. An A is not a reward for a
// network type: it needs clean answers from two independent reputation
// families and two passed guest tests, with nothing bad on record.
const (
	bandA, bandB, bandC, bandD = 90, 80, 70, 55
	topNeedsKinds              = 2
	topNeedsLive               = 2
)

// judgeQuality grades reputation and live findings only. Unknown is not a
// defect: a missing source costs nothing, but with no reputation or live
// answer at all there is no grade.
func judgeQuality(findings []Finding) QualityVerdict {
	verdict := QualityVerdict{Grade: GradeUnknown, Score: -1, Reasons: []Reason{}}
	kinds := map[Kind]bool{}
	livePassed, counted, bad := 0, 0, 0
	score := 100
	for index, finding := range findings {
		if finding.Axis != AxisReputation && finding.Axis != AxisLive {
			continue
		}
		switch finding.Signal {
		case SignalGood:
			counted++
			if finding.Axis == AxisLive {
				livePassed++
			} else if finding.Kind != "" {
				kinds[finding.Kind] = true
			}
		case SignalBad:
			counted++
			bad++
			score -= finding.Penalty
			verdict.Reasons = append(verdict.Reasons, Reason{
				Text: fmt.Sprintf("-%d %s", finding.Penalty, finding.Note), Findings: []int{index}})
		}
	}
	if counted == 0 {
		verdict.Reasons = append(verdict.Reasons, Reason{Text: "信誉和游客实测都没有读到结果, 不评级"})
		return verdict
	}
	score = max(score, 0)
	if score >= bandA && (len(kinds) < topNeedsKinds || livePassed < topNeedsLive || bad > 0) {
		score = bandA - 1
		verdict.Reasons = append(verdict.Reasons, Reason{Text: fmt.Sprintf(
			"封顶 B: A 需要至少 %d 类独立信誉来源干净 (现 %d) 且至少 %d 项实测通过 (现 %d)",
			topNeedsKinds, len(kinds), topNeedsLive, livePassed)})
	}
	if bad == 0 {
		verdict.Reasons = append(verdict.Reasons, Reason{Text: fmt.Sprintf(
			"读到的 %d 条信誉与实测结果都干净", counted)})
	}
	verdict.Score = score
	verdict.Grade = gradeOf(score)
	return verdict
}

func gradeOf(score int) Grade {
	switch {
	case score >= bandA:
		return GradeA
	case score >= bandB:
		return GradeB
	case score >= bandC:
		return GradeC
	case score >= bandD:
		return GradeD
	}
	return GradeF
}

// votes counts the classes sources gave for one check.
type votes struct {
	byClass map[NetClass][]int
	sources map[string]bool
}

func countVotes(findings []Finding, check Check) votes {
	tally := votes{byClass: map[NetClass][]int{}, sources: map[string]bool{}}
	for index, finding := range findings {
		if finding.Axis == AxisType && finding.Check == check && finding.Value != "" {
			class := NetClass(finding.Value)
			tally.byClass[class] = append(tally.byClass[class], index)
			tally.sources[finding.Source] = true
		}
	}
	return tally
}

func (v votes) hosting() []int { return v.byClass[NetHosting] }

// access is every class that means an access network rather than a host.
func (v votes) access() []int {
	all := []int{}
	for _, class := range []NetClass{NetISP, NetResidential, NetMobile, NetBusiness, NetEducation} {
		all = append(all, v.byClass[class]...)
	}
	return all
}

func (v votes) empty() bool { return len(v.sources) == 0 }

// judgeType reads the ASN-level and IP-level classifications. An access
// ASN whose IP-level answers say hosting is the usual pseudo-residential
// shape; residential stays at medium confidence at most because no public
// source can prove where the cable ends.
func judgeType(findings []Finding) TypeVerdict {
	verdict := TypeVerdict{Type: TypeUnknown, Reasons: []Reason{}}
	verdict.Origin = judgeOrigin(findings, &verdict.Reasons)
	asn, ip := countVotes(findings, CheckASNUsage), countVotes(findings, CheckIPUsage)
	mobile := ip.byClass[NetMobile]
	asnHosting, asnAccess := asn.hosting(), asn.access()
	ipHosting, ipAccess := ip.hosting(), ip.access()
	add := func(text string, indexes ...[]int) {
		merged := []int{}
		for _, list := range indexes {
			merged = append(merged, list...)
		}
		sort.Ints(merged)
		verdict.Reasons = append(verdict.Reasons, Reason{Text: text, Findings: merged})
	}
	switch {
	case asn.empty() && ip.empty():
		add("没有来源给出网络分类")
		return verdict
	case len(mobile) > 0 && len(ipHosting) == 0:
		verdict.Type = TypeMobile
		add("IP 级分类为移动网络", mobile)
	case len(asnHosting) > len(asnAccess):
		verdict.Type = TypeDatacenter
		add("ASN 分类为托管 / 机房", asnHosting)
	case len(asnAccess) > 0 && len(ipHosting) > 0:
		verdict.Type = TypePseudo
		add("ASN 是接入运营商, 但 IP 级分类为托管: 运营商广播, 机房部署", asnAccess, ipHosting)
	case len(asnAccess) > 0 && len(ipAccess) > 0:
		verdict.Type = TypeResidential
		add("ASN 与 IP 级分类都是接入网络, 没有托管标记", asnAccess, ipAccess)
	case ip.empty():
		add("只有 ASN 分类 (接入运营商), 缺 IP 级分类, 不判断部署", asnAccess)
		return verdict
	case asn.empty() && len(ipHosting) > len(ipAccess):
		verdict.Type = TypeDatacenter
		add("只有 IP 级分类, 多数为托管", ipHosting)
	case asn.empty() && len(ipAccess) > len(ipHosting):
		verdict.Type = TypeResidential
		add("只有 IP 级分类, 多数为接入网络; 缺 ASN 分类", ipAccess)
	default:
		add("分类互相矛盾, 无法判断", asnHosting, asnAccess, ipHosting, ipAccess)
		return verdict
	}
	verdict.Confidence = typeConfidence(verdict.Type, asn, ip)
	return verdict
}

func typeConfidence(kind IPType, asn, ip votes) Confidence {
	sources := map[string]bool{}
	for name := range asn.sources {
		sources[name] = true
	}
	for name := range ip.sources {
		sources[name] = true
	}
	contrary := false
	switch kind {
	case TypeDatacenter:
		contrary = len(asn.access()) > 0 || len(ip.access()) > 0
	case TypeResidential, TypeMobile:
		contrary = len(ip.hosting()) > 0 || len(asn.hosting()) > 0
	}
	confidence := ConfidenceLow
	switch {
	case len(sources) >= 3 && !contrary:
		confidence = ConfidenceHigh
	case len(sources) >= 2:
		confidence = ConfidenceMedium
	}
	if kind == TypeResidential && confidence == ConfidenceHigh {
		confidence = ConfidenceMedium
	}
	return confidence
}

// judgeOrigin compares the registry's country with where sources locate the
// exit; a range registered elsewhere is broadcast (广播).
func judgeOrigin(findings []Finding, reasons *[]Reason) Origin {
	registry, broadcast := -1, -1
	geo := map[string][]int{}
	for index, finding := range findings {
		switch finding.Check {
		case CheckRegistryCountry:
			registry = index
		case CheckGeoCountry:
			geo[finding.Value] = append(geo[finding.Value], index)
		case CheckBroadcast:
			if finding.Value == "true" {
				broadcast = index
			}
		}
	}
	located, votes := "", 0
	for country, indexes := range geo {
		if len(indexes) > votes || (len(indexes) == votes && country < located) {
			located, votes = country, len(indexes)
		}
	}
	switch {
	case registry >= 0 && located != "" && findings[registry].Value == located:
		*reasons = append(*reasons, Reason{Text: "登记国家与定位一致: 原生", Findings: append([]int{registry}, geo[located]...)})
		return OriginNative
	case registry >= 0 && located != "":
		*reasons = append(*reasons, Reason{Text: fmt.Sprintf("登记在 %s, 定位在 %s: 广播",
			findings[registry].Value, located), Findings: append([]int{registry}, geo[located]...)})
		return OriginBroadcast
	case broadcast >= 0:
		*reasons = append(*reasons, Reason{Text: "来源标记为广播 IP", Findings: []int{broadcast}})
		return OriginBroadcast
	}
	return OriginUnknown
}

// country returns the most common located country.
func country(findings []Finding) string {
	counts := map[string]int{}
	best := ""
	for _, finding := range findings {
		if finding.Check == CheckGeoCountry && finding.Value != "" {
			counts[finding.Value]++
			if counts[finding.Value] > counts[best] || (counts[finding.Value] == counts[best] && finding.Value < best) {
				best = finding.Value
			}
		}
	}
	return strings.ToUpper(best)
}

package ipquality

import "sort"

// Tag is a stable id group filters match on; Label is what the UI shows.
type Tag string

const (
	TagResidential Tag = "residential"
	TagISP         Tag = "isp"
	TagMobile      Tag = "mobile"
	TagDatacenter  Tag = "datacenter"
	TagHighRisk    Tag = "high-risk"
	TagClean       Tag = "clean"
	TagIPv6        Tag = "ipv6"
	TagAIOK        Tag = "ai-ok"
	TagClaude      Tag = "claude"
	TagOpenAI      Tag = "openai"
	TagGemini      Tag = "gemini"
	TagNetflix     Tag = "netflix"
	TagYouTube     Tag = "youtube"
)

// Labels are the owner-facing names of the tags.
var Labels = map[Tag]string{
	TagResidential: "住宅",
	TagISP:         "ISP",
	TagMobile:      "移动",
	TagDatacenter:  "机房",
	TagHighRisk:    "高风险",
	TagClean:       "纯净",
	TagIPv6:        "IPv6",
	TagAIOK:        "AI可用",
	TagClaude:      "Claude",
	TagOpenAI:      "OpenAI",
	TagGemini:      "Gemini",
	TagNetflix:     "Netflix",
	TagYouTube:     "YouTube",
}

const (
	// HighRiskAt and CleanBelow band Report.Risk into tags
	HighRiskAt = 60
	CleanBelow = 20
)

var serviceTags = map[Service]Tag{
	ServiceClaude: TagClaude, ServiceOpenAI: TagOpenAI, ServiceGemini: TagGemini,
	ServiceNetflix: TagNetflix, ServiceYouTube: TagYouTube,
}

// merge folds provider answers in priority order: the first non-empty value
// wins for identity fields, flags are OR-ed, risk keeps the highest.
func merge(all []Facts) Facts {
	merged := Facts{Risk: RiskUnknown}
	for _, facts := range all {
		if merged.IP == "" {
			merged.IP = facts.IP
		}
		if merged.ASN == 0 {
			merged.ASN = facts.ASN
		}
		if merged.Org == "" {
			merged.Org = facts.Org
		}
		if merged.Country == "" {
			merged.Country = facts.Country
		}
		if merged.City == "" {
			merged.City = facts.City
		}
		merged.Typed = merged.Typed || facts.Typed
		merged.Mobile = merged.Mobile || facts.Mobile
		merged.Datacenter = merged.Datacenter || facts.Datacenter
		merged.Hosting = merged.Hosting || facts.Hosting
		merged.Business = merged.Business || facts.Business
		merged.Proxy = merged.Proxy || facts.Proxy
		merged.VPN = merged.VPN || facts.VPN
		merged.Tor = merged.Tor || facts.Tor
		merged.Abuser = merged.Abuser || facts.Abuser
		merged.Risk = max(merged.Risk, facts.Risk)
	}
	return merged
}

// classifyType picks the network kind: mobile beats everything because
// carrier NAT ranges are often also flagged hosting by geo databases.
func classifyType(facts Facts) Type {
	switch {
	case !facts.Typed:
		return TypeUnknown
	case facts.Mobile:
		return TypeMobile
	case facts.Datacenter:
		return TypeDatacenter
	case facts.Hosting:
		return TypeHosting
	case facts.Proxy || facts.VPN || facts.Business:
		return TypeISP
	}
	return TypeResidential
}

// riskScore raises the provider score to the floor each flag implies.
func riskScore(facts Facts) int {
	risk := facts.Risk
	floors := []struct {
		on    bool
		floor int
	}{
		{facts.Tor, 95}, {facts.Abuser, 85}, {facts.VPN, 60}, {facts.Proxy, 55},
		{facts.Datacenter, 30}, {facts.Hosting, 25},
	}
	for _, rule := range floors {
		if rule.on {
			risk = max(risk, rule.floor)
		}
	}
	return risk
}

// Classify fills Type, Risk and Tags of report from the merged facts.
func Classify(report *Report, facts Facts) {
	report.Type = classifyType(facts)
	report.Risk = riskScore(facts)
	report.Tags = Tags(*report)
}

// Tags derives the tag set from a classified report, sorted for stable diffs.
func Tags(report Report) []Tag {
	tags := []Tag{}
	switch report.Type {
	case TypeResidential:
		tags = append(tags, TagResidential)
	case TypeISP:
		tags = append(tags, TagISP)
	case TypeMobile:
		tags = append(tags, TagMobile)
	case TypeDatacenter, TypeHosting:
		tags = append(tags, TagDatacenter)
	}
	switch {
	case report.Risk >= HighRiskAt:
		tags = append(tags, TagHighRisk)
	case report.Risk >= 0 && report.Risk < CleanBelow:
		tags = append(tags, TagClean)
	}
	if report.HasIPv6 {
		tags = append(tags, TagIPv6)
	}
	aiOK := true
	for _, service := range AIServices {
		if report.Unlock[service].Status != UnlockYes {
			aiOK = false
		}
	}
	if aiOK {
		tags = append(tags, TagAIOK)
	}
	for service, unlock := range report.Unlock {
		if tag, known := serviceTags[service]; known && unlock.Status == UnlockYes {
			tags = append(tags, tag)
		}
	}
	sort.Slice(tags, func(i, j int) bool { return tags[i] < tags[j] })
	return tags
}

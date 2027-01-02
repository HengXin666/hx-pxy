package ipaudit

// Band is the purity band users filter nodes by, read from the type and quality verdicts the audit already
// gives; it adds no score of its own
type Band string

const (
	BandNativeResidential Band = "native-residential"
	BandClean             Band = "clean"
	BandFair              Band = "fair"
	BandPolluted          Band = "polluted"
	BandUnknown           Band = "unknown"
)

// BandInfo is one band in display order
type BandInfo struct {
	ID    Band   `json:"id"`
	Label string `json:"label"`
	Rule  string `json:"rule"`
}

// Bands are every band from purest to unknown
var Bands = []BandInfo{
	{ID: BandNativeResidential, Label: "原生住宅", Rule: "住宅或移动, 原生, 等级 A/B"},
	{ID: BandClean, Label: "干净", Rule: "等级 A/B"},
	{ID: BandFair, Label: "一般", Rule: "等级 C"},
	{ID: BandPolluted, Label: "已污染", Rule: "等级 D/F"},
	{ID: BandUnknown, Label: "未知", Rule: "没有评级"},
}

// BandOf maps one audit to its band; an unknown grade is never clean
/*
纯净档: 由已有的等级, 类型与原生/广播推出, 不另算分
.agents/notes/implemented/feature/2027-01-02-purity-bands.md
*/
func BandOf(ipType IPType, origin Origin, grade Grade) Band {
	switch grade {
	case GradeA, GradeB:
		if (ipType == TypeResidential || ipType == TypeMobile) && origin == OriginNative {
			return BandNativeResidential
		}
		return BandClean
	case GradeC:
		return BandFair
	case GradeD, GradeF:
		return BandPolluted
	}
	return BandUnknown
}

// BandLabel is the Chinese label of a band, empty for an unknown id
func BandLabel(band Band) string {
	for _, info := range Bands {
		if info.ID == band {
			return info.Label
		}
	}
	return ""
}

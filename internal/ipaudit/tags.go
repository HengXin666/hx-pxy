package ipaudit

import (
	"sort"
	"strings"
)

// Tag is a stable id groups filter on; Labels holds what the UI shows
type Tag string

const (
	TagDatacenter  Tag = "datacenter"
	TagPseudo      Tag = "pseudo-residential"
	TagResidential Tag = "residential"
	TagMobile      Tag = "mobile"
	TagNative      Tag = "native"
	TagBroadcast   Tag = "broadcast"
	TagClaude      Tag = "claude"
	TagOpenAI      Tag = "openai"
	TagGemini      Tag = "gemini"
	// TagGeminiRegion is Gemini usable and the region it reported is one it
	// serves; an older report without the region check lacks it (#235)
	TagGeminiRegion Tag = "gemini-region"
	// TagAIClean is every AI service reachable on an exit graded B or better
	TagAIClean Tag = "ai-clean"
	TagNetflix Tag = "netflix"
	TagYouTube Tag = "youtube-premium"
)

// GradeTag is "grade-a" .. "grade-f"
func GradeTag(grade Grade) Tag { return Tag("grade-" + strings.ToLower(string(grade))) }

// Labels are the owner-facing names of the tags
var Labels = map[Tag]string{
	TagDatacenter: "机房", TagPseudo: "伪家宽", TagResidential: "住宅", TagMobile: "移动",
	TagNative: "原生", TagBroadcast: "广播",
	TagClaude: "Claude", TagOpenAI: "OpenAI", TagGemini: "Gemini", TagGeminiRegion: "Gemini 地区已核实", TagAIClean: "AI纯净",
	TagNetflix: "Netflix", TagYouTube: "YouTube Premium",
	GradeTag(GradeA): "A", GradeTag(GradeB): "B", GradeTag(GradeC): "C", GradeTag(GradeD): "D", GradeTag(GradeF): "F",
}

var typeTags = map[IPType]Tag{
	TypeDatacenter: TagDatacenter, TypePseudo: TagPseudo, TypeResidential: TagResidential, TypeMobile: TagMobile,
}

var serviceTags = map[Service]Tag{ServiceClaude: TagClaude, ServiceOpenAI: TagOpenAI, ServiceGemini: TagGemini}

var streamTags = map[Stream]Tag{StreamNetflix: TagNetflix, StreamYouTube: TagYouTube}

// Tags derives the tag set from a judged report, sorted for stable diffs
// Unknown verdicts add no tag
func Tags(report Report) []Tag {
	tags := []Tag{}
	if tag, ok := typeTags[report.Type.Type]; ok {
		tags = append(tags, tag)
	}
	switch report.Type.Origin {
	case OriginNative:
		tags = append(tags, TagNative)
	case OriginBroadcast:
		tags = append(tags, TagBroadcast)
	}
	if report.Quality.Grade != GradeUnknown && report.Quality.Grade != "" {
		tags = append(tags, GradeTag(report.Quality.Grade))
	}
	allAI := true
	for _, service := range AIServices {
		if report.AI[service].Access == AccessYes {
			tags = append(tags, serviceTags[service])
		} else {
			allAI = false
		}
	}
	if gemini := report.AI[ServiceGemini]; gemini.Access == AccessYes && gemini.Region != "" && !geminiUnsupported[gemini.Region] {
		tags = append(tags, TagGeminiRegion)
	}
	if allAI && (report.Quality.Grade == GradeA || report.Quality.Grade == GradeB) {
		tags = append(tags, TagAIClean)
	}
	for _, stream := range StreamServices {
		if report.Streaming[stream].Access == AccessYes {
			tags = append(tags, streamTags[stream])
		}
	}
	sort.Slice(tags, func(i, j int) bool { return tags[i] < tags[j] })
	return tags
}

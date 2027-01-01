package ipaudit

// Class is a stable id for one automatic proxy group; the dashboard and the
// API filter on it, Group is the name users select and route rules to
type Class string

const (
	ClassResidentialClean Class = "residential-clean"
	ClassDatacenterClean  Class = "datacenter-clean"
	ClassAI               Class = "ai"
	ClassGemini           Class = "gemini"
	ClassStreaming        Class = "streaming"
	ClassPolluted         Class = "polluted"
)

// ClassInfo is one class in group order
type ClassInfo struct {
	ID    Class  `json:"id"`
	Group string `json:"group"`
	Rule  string `json:"rule"`
}

// GeminiGroup is the Gemini class's group; the built-in Google AI route
// follows its members (dataplane/mihomo/compiler_client_google_ai.go)
const GeminiGroup = "Gemini 可用"

// Classes are the automatic groups in the order they are added
var Classes = []ClassInfo{
	{ID: ClassResidentialClean, Group: "住宅干净", Rule: "住宅或移动, 等级 A/B"},
	{ID: ClassDatacenterClean, Group: "机房干净", Rule: "机房或伪家宽, 等级 A/B"},
	{ID: ClassAI, Group: "AI 可用", Rule: "Claude, OpenAI, Gemini 都可用, 等级 A..C"},
	{ID: ClassGemini, Group: GeminiGroup, Rule: "Gemini 可用且它报出的地区受支持 (不含中国大陆, 香港, 澳门等), 等级 A..C"},
	{ID: ClassStreaming, Group: "流媒体可用", Rule: "Netflix 非自制剧可看, 等级 A..C"},
	{ID: ClassPolluted, Group: "已污染", Rule: "等级 D/F"},
}

// Classify maps one stored summary to its classes; unknown type or grade
// puts the exit in no class
/*
自动 IP 质量分类: 按出口去重的后台验货, 五个分类组, 标签变了才重建
.agents/notes/implemented/feature/2026-12-30-ip-auto-class.md
*/
func Classify(ipType IPType, grade Grade, tags []Tag) []Class {
	has := map[Tag]bool{}
	for _, tag := range tags {
		has[tag] = true
	}
	clean := grade == GradeA || grade == GradeB
	usable := clean || grade == GradeC
	classes := []Class{}
	switch {
	case clean && (ipType == TypeResidential || ipType == TypeMobile):
		classes = append(classes, ClassResidentialClean)
	case clean && (ipType == TypeDatacenter || ipType == TypePseudo):
		classes = append(classes, ClassDatacenterClean)
	}
	if usable && has[TagClaude] && has[TagOpenAI] && has[TagGemini] {
		classes = append(classes, ClassAI)
	}
	if usable && has[TagGeminiRegion] {
		classes = append(classes, ClassGemini)
	}
	if usable && has[TagNetflix] {
		classes = append(classes, ClassStreaming)
	}
	if grade == GradeD || grade == GradeF {
		classes = append(classes, ClassPolluted)
	}
	return classes
}

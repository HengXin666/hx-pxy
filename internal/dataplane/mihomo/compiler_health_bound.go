package mihomo

import (
	"github.com/HengXin666/hx-pxy/internal/pipeline"
	"github.com/HengXin666/hx-pxy/internal/proxygroup"
)

// autoTestedMemberCap is how many subscription nodes a group Mihomo
// health-checks on its own (url-test, fallback, every load-balance variant)
// carries when its spec sets no limit. Mihomo tests every member of such a
// group at each interval and at every config load, ten at a time with a 5 s
// timeout; a pool of 2,000 mostly dead nodes keeps it testing without pause
// 200 members finish one pass in under two minutes in the worst case
const autoTestedMemberCap = 200

// autoTestedRetain keeps a capped pool's members stable between applies:
// a newcomer takes a seat only when it is 50 ms faster than the member it
// replaces and that member has held the seat for 30 minutes, so probe
// jitter does not rewrite the document and reload Mihomo
var autoTestedRetain = pipeline.RetainSpec{Margin: 50, MinDwellSeconds: 1800}

// mihomoHealthChecks reports whether Mihomo tests the members of a group of
// this strategy by itself (compileGroup emits url, interval and lazy for it)
func mihomoHealthChecks(strategy string) bool {
	switch strategy {
	case "url-test", "fallback", "round-robin", "consistent-hashing", "sticky-sessions":
		return true
	}
	return false
}

/*
Mihomo 自己测速的组默认最多带 200 个订阅节点, 成员在两次应用之间保持稳定
.agents/notes/implemented/bug-fix/2026-12-28-bounded-mihomo-health-checks.md
*/
func boundAutoTested(strategy string, spec proxygroup.SourceSpec) proxygroup.SourceSpec {
	if !mihomoHealthChecks(strategy) || spec.Limit > 0 {
		return spec
	}
	spec.Limit = autoTestedMemberCap
	if spec.Retain == nil {
		retain := autoTestedRetain
		spec.Retain = &retain
	}
	return spec
}

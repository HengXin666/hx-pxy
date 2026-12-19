//go:build !linux

package mihomo

// newSystemRuleTable is nil off Linux: there is no client TUN bypass there.
func newSystemRuleTable() ruleTable { return nil }

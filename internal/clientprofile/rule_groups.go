package clientprofile

import (
	"context"
	"fmt"
	"sort"
	"strings"
)

// Rule grouping for GET /rules/groups (CLIENT_API §3.4). A desktop profile
// holds hundreds of rules, most of them long runs of one policy from one
// source (a bilibili DIRECT block, an ad REJECT block); a flat table buries
// the few rules that matter. Grouping is pure so it is tested without a
// data plane.
// See .agents/notes/implemented/feature/2026-12-19-client-tests-and-rule-groups.md.

// RuleGroupBy is how GroupRules folds the table.
type RuleGroupBy string

const (
	// RuleGroupSegment folds consecutive rules with the same source and
	// policy; the groups keep match order, so reading them top to bottom is
	// still reading the table top to bottom.
	RuleGroupSegment RuleGroupBy = "segment"
	RuleGroupSource  RuleGroupBy = "source"
	RuleGroupProxy   RuleGroupBy = "proxy"
	RuleGroupType    RuleGroupBy = "type"
)

// IndexedRule is a rule with its 1-based position in the table. A RULE-SET
// rule carries its provider's behavior and rule count.
type IndexedRule struct {
	Index int `json:"index"`
	Rule
	SetBehavior string `json:"setBehavior,omitempty"`
	SetCount    int    `json:"setCount,omitempty"`
}

// RuleGroup is one folded block. Count is the rows that matched the query,
// Total the rows of the block; Coverage adds the rules inside its RULE-SETs.
type RuleGroup struct {
	Key      string        `json:"key"`
	Label    string        `json:"label"`
	Source   string        `json:"source,omitempty"`
	Proxy    string        `json:"proxy,omitempty"`
	Type     string        `json:"type,omitempty"`
	First    int           `json:"first"`
	Last     int           `json:"last"`
	Count    int           `json:"count"`
	Total    int           `json:"total"`
	RuleSets int           `json:"ruleSets"`
	Coverage int           `json:"coverage"`
	Rules    []IndexedRule `json:"rules"`
}

// RuleGroups is the answer of GET /rules/groups.
type RuleGroups struct {
	By        RuleGroupBy    `json:"by"`
	Query     string         `json:"query"`
	Total     int            `json:"total"`
	Matched   int            `json:"matched"`
	Groups    []RuleGroup    `json:"groups"`
	Providers []RuleProvider `json:"providers"`
}

// SourceLabel is the short Chinese label the clients show for a rule source.
func SourceLabel(source string) string {
	switch {
	case source == SourceProfile:
		return "订阅"
	case source == SourceClient:
		return "客户端"
	case strings.HasPrefix(source, "enhancement:"):
		return "增强 · " + strings.TrimPrefix(source, "enhancement:")
	case strings.HasPrefix(source, "global:"):
		return "全局 · " + strings.TrimPrefix(source, "global:")
	case source == "":
		return "未知"
	}
	return source
}

// IsRuleSet reports a RULE-SET rule; Mihomo's controller spells it RuleSet.
func IsRuleSet(ruleType string) bool {
	return strings.EqualFold(ruleType, "RuleSet") || strings.EqualFold(ruleType, "RULE-SET")
}

// GroupRules folds rules by `by`, keeping only rows that contain query
// (case-insensitive, over type, payload, policy and source).
func GroupRules(rules []Rule, providers []RuleProvider, by RuleGroupBy, query string) (RuleGroups, error) {
	if by == "" {
		by = RuleGroupSegment
	}
	switch by {
	case RuleGroupSegment, RuleGroupSource, RuleGroupProxy, RuleGroupType:
	default:
		return RuleGroups{}, fmt.Errorf("%w: by must be segment, source, proxy or type", ErrInvalid)
	}
	sets := make(map[string]RuleProvider, len(providers))
	for _, provider := range providers {
		sets[provider.Name] = provider
	}
	query = strings.TrimSpace(query)
	needle := strings.ToLower(query)
	result := RuleGroups{By: by, Query: query, Total: len(rules), Groups: []RuleGroup{}, Providers: providers}
	if result.Providers == nil {
		result.Providers = []RuleProvider{}
	}
	byKey := map[string]int{}
	previousKey := ""
	for position, rule := range rules {
		key, label := groupKey(by, rule, position, previousKey, rules)
		previousKey = key
		slot, seen := byKey[key]
		if !seen {
			slot = len(result.Groups)
			byKey[key] = slot
			group := RuleGroup{Key: key, Label: label, First: position + 1, Rules: []IndexedRule{}}
			switch by {
			case RuleGroupSegment:
				group.Source, group.Proxy = rule.Source, rule.Proxy
			case RuleGroupSource:
				group.Source = rule.Source
			case RuleGroupProxy:
				group.Proxy = rule.Proxy
			case RuleGroupType:
				group.Type = rule.Type
			}
			result.Groups = append(result.Groups, group)
		}
		group := &result.Groups[slot]
		group.Last = position + 1
		group.Total++
		row := IndexedRule{Index: position + 1, Rule: rule}
		if IsRuleSet(rule.Type) {
			group.RuleSets++
			if provider, known := sets[rule.Payload]; known {
				row.SetBehavior, row.SetCount = provider.Behavior, provider.RuleCount
				group.Coverage += provider.RuleCount
			}
		} else {
			group.Coverage++
		}
		if needle == "" || ruleMatches(rule, needle) {
			group.Rules = append(group.Rules, row)
			group.Count++
			result.Matched++
		}
	}
	kept := result.Groups[:0]
	for _, group := range result.Groups {
		if group.Count > 0 {
			kept = append(kept, group)
		}
	}
	result.Groups = kept
	if by == RuleGroupProxy || by == RuleGroupType {
		sort.SliceStable(result.Groups, func(i, j int) bool { return result.Groups[i].Total > result.Groups[j].Total })
	}
	return result, nil
}

func groupKey(by RuleGroupBy, rule Rule, position int, previousKey string, rules []Rule) (string, string) {
	switch by {
	case RuleGroupSource:
		return "source:" + rule.Source, SourceLabel(rule.Source)
	case RuleGroupProxy:
		return "proxy:" + rule.Proxy, rule.Proxy
	case RuleGroupType:
		return "type:" + rule.Type, rule.Type
	}
	if position > 0 && rules[position-1].Source == rule.Source && rules[position-1].Proxy == rule.Proxy {
		return previousKey, ""
	}
	return fmt.Sprintf("segment:%d", position+1), SourceLabel(rule.Source) + " → " + rule.Proxy
}

func ruleMatches(rule Rule, needle string) bool {
	for _, field := range []string{rule.Type, rule.Payload, rule.Proxy, rule.Source, SourceLabel(rule.Source)} {
		if strings.Contains(strings.ToLower(field), needle) {
			return true
		}
	}
	return false
}

// RuleGroups folds the running rule table (GET /rules/groups).
func (s *Service) RuleGroups(ctx context.Context, by RuleGroupBy, query string) (RuleGroups, error) {
	if err := s.requireDataplane(); err != nil {
		return RuleGroups{}, err
	}
	rules, err := s.dataplane.ClientRules(ctx)
	if err != nil {
		return RuleGroups{}, err
	}
	providers, err := s.dataplane.RuleProviders(ctx)
	if err != nil {
		return RuleGroups{}, err
	}
	return GroupRules(rules, providers, by, query)
}

// RuleProviders lists the running rule providers by name.
func (s *Service) RuleProviders(ctx context.Context) ([]RuleProvider, error) {
	if err := s.requireDataplane(); err != nil {
		return nil, err
	}
	providers, err := s.dataplane.RuleProviders(ctx)
	if err != nil {
		return nil, err
	}
	sort.Slice(providers, func(i, j int) bool { return providers[i].Name < providers[j].Name })
	return providers, nil
}

// RefreshRuleProvider downloads one provider again and answers its new
// state; rules changing do not move the revision (the document is unchanged).
func (s *Service) RefreshRuleProvider(ctx context.Context, name string) (RuleProvider, error) {
	if err := s.requireDataplane(); err != nil {
		return RuleProvider{}, err
	}
	if strings.TrimSpace(name) == "" {
		return RuleProvider{}, fmt.Errorf("%w: provider name is required", ErrInvalid)
	}
	if err := s.dataplane.RefreshRuleProvider(ctx, name); err != nil {
		return RuleProvider{}, err
	}
	providers, err := s.dataplane.RuleProviders(ctx)
	if err != nil {
		return RuleProvider{}, err
	}
	for _, provider := range providers {
		if provider.Name == name {
			return provider, nil
		}
	}
	return RuleProvider{}, ErrNotFound
}

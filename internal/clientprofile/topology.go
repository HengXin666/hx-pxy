package clientprofile

// The rule routing topology (CLIENT_API §3.4.3): every rule of the compiled
// active profile in order, where it sends traffic, and how many live
// connections it matched right now.

import (
	"context"
	"fmt"
	"strings"
)

// Target kinds of a topology rule.
const (
	TargetGroup   = "group"
	TargetNode    = "node"
	TargetDirect  = "direct"
	TargetReject  = "reject"
	TargetSubRule = "sub-rule"
	TargetOther   = "other"   // PASS, COMPATIBLE and other built-ins
	TargetMissing = "missing" // names nothing the config has
)

const (
	defaultTopologyLimit = 200
	maxTopologyLimit     = 500
)

// TopologyQuery filters and pages the rule list; every filter is optional.
type TopologyQuery struct {
	Q          string // substring of the rule text, case-insensitive
	Target     string // exact target name
	Kind       string // one target kind
	HitOnly    bool   // only rules a live connection matched
	EditedOnly bool   // only rules the user retargeted
	Offset     int
	Limit      int
}

// TopologyRule is one rule and where it goes.
type TopologyRule struct {
	Index      int    `json:"index"`
	Text       string `json:"text"`
	Type       string `json:"type"`
	Payload    string `json:"payload"`
	Target     string `json:"target"`
	TargetKind string `json:"targetKind"`
	Source     string `json:"source"`
	Fallback   bool   `json:"fallback"` // MATCH: everything no earlier rule took
	Edited     bool   `json:"edited"`   // retargeted through the rules layer
	Hits       int    `json:"hits"`     // live connections that matched it
	Rate       int64  `json:"rate"`     // their bytes/s, up + down
}

// TopologyGroup is one group a listed rule targets.
type TopologyGroup struct {
	Name  string `json:"name"`
	Type  string `json:"type"`
	Now   string `json:"now"`
	Size  int    `json:"size"`
	User  bool   `json:"user"`  // a node group the user made (node_groups.go)
	Rules int    `json:"rules"` // rules of the whole list that target it
}

// Topology is one page of the rule list.
type Topology struct {
	Revision uint64                   `json:"revision"`
	Profile  string                   `json:"profile"`
	AllRules int                      `json:"allRules"`
	Total    int                      `json:"total"` // after the filters
	Offset   int                      `json:"offset"`
	Limit    int                      `json:"limit"`
	Rules    []TopologyRule           `json:"rules"`
	Groups   map[string]TopologyGroup `json:"groups"`
	Kinds    map[string]int           `json:"kinds"` // rules per target kind, whole list
	// HitsKnown is false when the live connections could not be read
	HitsKnown   bool `json:"hitsKnown"`
	Connections int  `json:"connections"`
}

/*
规则路由拓扑: 以编译后的配置列出全部规则, 实时连接只叠加命中数
.agents/notes/implemented/feature/2027-01-02-rule-topology.md
*/
func (s *Service) Topology(ctx context.Context, query TopologyQuery) (Topology, error) {
	if query.Limit <= 0 {
		query.Limit = defaultTopologyLimit
	}
	if query.Limit > maxTopologyLimit || query.Offset < 0 {
		return Topology{}, fmt.Errorf("%w: limit is at most %d and offset not negative", ErrInvalid, maxTopologyLimit)
	}
	revision := s.Revision()
	settings, err := s.Settings(ctx)
	if err != nil {
		return Topology{}, err
	}
	document, err := s.ClientDocument(ctx)
	if err != nil {
		return Topology{}, err
	}
	retarget := map[string]string{}
	userGroups := map[string]bool{}
	if settings.ActiveProfile != "" {
		layers, err := s.layers(ctx, settings.ActiveProfile)
		if err != nil {
			return Topology{}, err
		}
		if layer, err := ParseConfig([]byte(layers[KindRules])); err == nil {
			retarget = parseRetarget(layer["retarget"])
		}
		for _, name := range userGroupNames(layers[KindGroups]) {
			userGroups[name] = true
		}
	}
	rules, kinds := topologyRules(document, retarget)
	result := Topology{
		Revision: revision, Profile: settings.ActiveProfile, AllRules: len(rules),
		Offset: query.Offset, Limit: query.Limit, Kinds: kinds, Groups: map[string]TopologyGroup{},
	}
	if s.dataplane != nil {
		if snapshot, err := s.dataplane.Connections(ctx); err == nil {
			result.HitsKnown = true
			result.Connections = len(snapshot.Items)
			countHits(rules, snapshot.Items)
		}
	}
	filtered := filterTopology(rules, query)
	result.Total = len(filtered)
	end := min(query.Offset+query.Limit, len(filtered))
	if query.Offset < end {
		result.Rules = filtered[query.Offset:end]
	} else {
		result.Rules = []TopologyRule{}
	}
	result.Groups = s.topologyGroups(ctx, document.Config, rules, result.Rules, userGroups)
	return result, nil
}

func topologyRules(document Document, retarget map[string]string) ([]TopologyRule, map[string]int) {
	groups := map[string]bool{}
	for _, entry := range asList(document.Config["proxy-groups"]) {
		groups[itemName(entry)] = true
	}
	nodes := map[string]bool{}
	for _, entry := range asList(document.Config["proxies"]) {
		nodes[itemName(entry)] = true
	}
	list := asList(document.Config["rules"])
	rules := make([]TopologyRule, 0, len(list))
	kinds := map[string]int{}
	for index, rule := range list {
		parts := parseRuleParts(rule)
		item := TopologyRule{
			Index: index, Text: ruleText(rule), Type: parts.Type, Payload: parts.Payload, Target: parts.Target,
			Fallback: parts.Type == "MATCH" || parts.Type == "FINAL",
		}
		if index < len(document.RuleSources) {
			item.Source = document.RuleSources[index]
		}
		_, item.Edited = retarget[parts.Key]
		item.TargetKind = targetKind(parts, groups, nodes)
		kinds[item.TargetKind]++
		rules = append(rules, item)
	}
	return rules, kinds
}

func targetKind(parts RuleParts, groups, nodes map[string]bool) string {
	switch upper := strings.ToUpper(parts.Target); {
	case parts.Type == "SUB-RULE":
		return TargetSubRule
	case groups[parts.Target]:
		return TargetGroup
	case nodes[parts.Target]:
		return TargetNode
	case upper == "DIRECT":
		return TargetDirect
	case upper == "REJECT" || upper == "REJECT-DROP":
		return TargetReject
	case upper == "PASS" || upper == "COMPATIBLE" || upper == "GLOBAL":
		return TargetOther
	}
	return TargetMissing
}

// hitKey matches a config rule to the rule Mihomo reports on a connection:
// Mihomo names types in CamelCase (DomainSuffix) where the config writes
// DOMAIN-SUFFIX, so both sides drop case and separators.
func hitKey(ruleType, payload string) string {
	normalized := strings.NewReplacer("-", "", "_", "").Replace(strings.ToLower(ruleType))
	if normalized == "ipcidr6" {
		normalized = "ipcidr"
	}
	if normalized == "final" {
		normalized = "match"
	}
	return normalized + "\x00" + payload
}

// countHits adds each connection to the first rule with its type and
// payload, the one Mihomo matched (a later identical rule never matches).
func countHits(rules []TopologyRule, connections []Connection) {
	first := make(map[string]int, len(rules))
	for index := len(rules) - 1; index >= 0; index-- {
		first[hitKey(rules[index].Type, rules[index].Payload)] = index
	}
	for _, connection := range connections {
		if index, ok := first[hitKey(connection.Rule, connection.RulePayload)]; ok {
			rules[index].Hits++
			rules[index].Rate += connection.UpSpeed + connection.DownSpeed
		}
	}
}

func filterTopology(rules []TopologyRule, query TopologyQuery) []TopologyRule {
	needle := strings.ToLower(strings.TrimSpace(query.Q))
	if needle == "" && query.Target == "" && query.Kind == "" && !query.HitOnly && !query.EditedOnly {
		return rules
	}
	kept := make([]TopologyRule, 0)
	for _, rule := range rules {
		switch {
		case needle != "" && !strings.Contains(strings.ToLower(rule.Text), needle):
		case query.Target != "" && rule.Target != query.Target:
		case query.Kind != "" && rule.TargetKind != query.Kind:
		case query.HitOnly && rule.Hits == 0:
		case query.EditedOnly && !rule.Edited:
		default:
			kept = append(kept, rule)
		}
	}
	return kept
}

// topologyGroups describes the groups the page's rules target; `now` comes
// from the running data plane and stays empty when it cannot answer.
func (s *Service) topologyGroups(ctx context.Context, config map[string]any, all, page []TopologyRule, user map[string]bool) map[string]TopologyGroup {
	result := map[string]TopologyGroup{}
	for _, rule := range page {
		if rule.TargetKind == TargetGroup {
			result[rule.Target] = TopologyGroup{Name: rule.Target, User: user[rule.Target]}
		}
	}
	if len(result) == 0 {
		return result
	}
	for _, rule := range all {
		if group, ok := result[rule.Target]; ok && rule.TargetKind == TargetGroup {
			group.Rules++
			result[rule.Target] = group
		}
	}
	for _, entry := range asList(config["proxy-groups"]) {
		mapping, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		if group, ok := result[itemName(mapping)]; ok {
			group.Type = strings.TrimSpace(fmt.Sprint(mapping["type"]))
			group.Size = len(asList(mapping["proxies"]))
			result[group.Name] = group
		}
	}
	if s.dataplane == nil {
		return result
	}
	if running, err := s.dataplane.ClientGroups(ctx); err == nil {
		for _, live := range running {
			if group, ok := result[live.Name]; ok {
				group.Now = live.Now
				if len(live.All) > 0 {
					group.Size = len(live.All)
				}
				result[live.Name] = group
			}
		}
	}
	return result
}

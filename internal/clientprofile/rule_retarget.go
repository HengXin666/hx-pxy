package clientprofile

// Pointing one rule at another target from the topology (CLIENT_API §3.4.3):
// the change is a `retarget` entry in the active profile's rules layer, so it
// is visible, revertible and goes through commit like every layer edit.

import (
	"context"
	"fmt"
	"strings"
)

// RetargetResult is the rule as it now reads.
type RetargetResult struct {
	Rule   string `json:"rule"`
	Key    string `json:"key"`
	Target string `json:"target"`
	Scope  string `json:"scope"`
	Kind   Kind   `json:"kind"`
}

// RetargetRule sends rule (its text as the topology lists it) to target; an
// empty target drops the override and the rule goes back to its own target.
func (s *Service) RetargetRule(ctx context.Context, rule, target string, expected *uint64) (RetargetResult, error) {
	rule, target = ruleText(rule), strings.TrimSpace(target)
	if rule == "" {
		return RetargetResult{}, fmt.Errorf("%w: rule is required", ErrInvalid)
	}
	if strings.ContainsAny(target, ",\n") {
		return RetargetResult{}, fmt.Errorf("%w: target must be one name", ErrInvalid)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkRevision(expected); err != nil {
		return RetargetResult{}, err
	}
	current, err := s.loadCandidate(ctx)
	if err != nil {
		return RetargetResult{}, err
	}
	if current.profile == nil {
		return RetargetResult{}, fmt.Errorf("%w: no active profile", ErrInvalid)
	}
	document, err := current.compose(ctx)
	if err != nil {
		return RetargetResult{}, err
	}
	parts, found := findRuleText(document.Config, rule)
	if !found {
		return RetargetResult{}, ErrNotFound
	}
	if parts.Target == "" || parts.Type == "SUB-RULE" {
		return RetargetResult{}, fmt.Errorf("%w: %s rules cannot be pointed at a proxy", ErrInvalid, parts.Type)
	}
	if target != "" && !validTarget(document.Config, target) {
		return RetargetResult{}, fmt.Errorf("%w: no group or node named %q", ErrInvalid, target)
	}
	previous := current.profileLayers[KindRules]
	layer, err := setRetarget(previous, parts.Key, target)
	if err != nil {
		return RetargetResult{}, compileFailed(fmt.Errorf("rules layer: %w", err))
	}
	next := current
	next.profileLayers = withLayer(current.profileLayers, KindRules, layer)
	composed, err := next.compose(ctx)
	if err != nil {
		return RetargetResult{}, err
	}
	after, afterText, found := findRuleByKey(composed.Config, parts.Key)
	if !found || target != "" && after.Target != target {
		return RetargetResult{}, fmt.Errorf("%w: this rule is added after the rules layer (a script or global layer); edit that layer", ErrInvalid)
	}
	scope := current.profile.ID
	if err := s.commit(ctx, next, true,
		func(ctx context.Context) error { return s.putLayer(ctx, scope, KindRules, layer) },
		func(ctx context.Context) error { return s.putLayer(ctx, scope, KindRules, previous) }); err != nil {
		return RetargetResult{}, err
	}
	return RetargetResult{Rule: afterText, Key: parts.Key, Target: after.Target, Scope: scope, Kind: KindRules}, nil
}

func findRuleText(config map[string]any, text string) (RuleParts, bool) {
	for _, rule := range asList(config["rules"]) {
		if ruleText(rule) == text {
			return parseRuleParts(rule), true
		}
	}
	return RuleParts{}, false
}

func findRuleByKey(config map[string]any, key string) (RuleParts, string, bool) {
	for _, rule := range asList(config["rules"]) {
		if parts := parseRuleParts(rule); parts.Key == key {
			return parts, ruleText(rule), true
		}
	}
	return RuleParts{}, "", false
}

// validTarget: a group, a node, or a built-in a rule may name.
func validTarget(config map[string]any, target string) bool {
	switch strings.ToUpper(target) {
	case "DIRECT", "REJECT", "REJECT-DROP", "PASS":
		return true
	}
	for _, key := range []string{"proxy-groups", "proxies"} {
		for _, entry := range asList(config[key]) {
			if itemName(entry) == target {
				return true
			}
		}
	}
	return false
}

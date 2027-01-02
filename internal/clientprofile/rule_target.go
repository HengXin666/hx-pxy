package clientprofile

// Rule targets: reading where a Clash rule sends traffic, and the rules
// layer's `retarget` key that points a rule at another target in place.

import (
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

// splitRuleFields splits a rule at the commas outside parentheses, so a
// logical rule's payload stays one field.
func splitRuleFields(text string) []string {
	var fields []string
	depth, start := 0, 0
	for index, char := range text {
		switch char {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				fields = append(fields, strings.TrimSpace(text[start:index]))
				start = index + 1
			}
		}
	}
	return append(fields, strings.TrimSpace(text[start:]))
}

// targetIndex is the field that names the target: second for MATCH, third
// for every other rule; -1 when the rule is too short to have one.
func targetIndex(fields []string) int {
	index := 2
	if head := strings.ToUpper(fields[0]); head == "MATCH" || head == "FINAL" {
		index = 1
	}
	if index >= len(fields) {
		return -1
	}
	return index
}

// RuleParts is one rule read apart.
type RuleParts struct {
	Type    string
	Payload string
	Target  string
	// Key is the rule without its target: what `retarget` is keyed by, so an
	// override survives the subscription changing the rule's own target
	Key string
}

func parseRuleParts(rule any) RuleParts {
	fields := splitRuleFields(ruleText(rule))
	parts := RuleParts{Type: strings.ToUpper(fields[0])}
	index := targetIndex(fields)
	if index < 0 {
		parts.Key = strings.Join(fields, ",")
		return parts
	}
	if index == 2 {
		parts.Payload = fields[1]
	}
	parts.Target = fields[index]
	rest := append(append([]string{}, fields[:index]...), fields[index+1:]...)
	parts.Key = strings.Join(rest, ",")
	return parts
}

// withTarget rewrites one rule's target, keeping its options.
func withTarget(rule any, target string) string {
	fields := splitRuleFields(ruleText(rule))
	index := targetIndex(fields)
	if index < 0 {
		return ruleText(rule)
	}
	fields[index] = target
	return strings.Join(fields, ",")
}

// applyRetarget points every rule whose key is in retarget at its new target.
func applyRetarget(config map[string]any, retarget map[string]string) {
	if len(retarget) == 0 {
		return
	}
	rules := asList(config["rules"])
	for index, rule := range rules {
		if target, ok := retarget[parseRuleParts(rule).Key]; ok && target != "" {
			rules[index] = withTarget(rule, target)
		}
	}
	config["rules"] = rules
}

func parseRetarget(value any) map[string]string {
	mapping, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	result := make(map[string]string, len(mapping))
	for key, target := range mapping {
		result[ruleText(key)] = strings.TrimSpace(fmt.Sprint(target))
	}
	return result
}

// setRetarget sets (target != "") or clears one `retarget` entry of a rules
// layer, keeping the rest of the text as written.
func setRetarget(content, key, target string) (string, error) {
	document, root, err := layerRoot(content)
	if err != nil {
		return "", err
	}
	var mapping *yaml.Node
	for index := 0; index+1 < len(root.Content); index += 2 {
		if root.Content[index].Value == "retarget" {
			mapping = root.Content[index+1]
		}
	}
	if mapping == nil {
		if target == "" {
			return content, nil
		}
		mapping = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		root.Content = append(root.Content, scalar("retarget"), mapping)
	}
	if mapping.Kind == yaml.ScalarNode && (mapping.Tag == "!!null" || mapping.Value == "") {
		*mapping = yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	}
	if mapping.Kind != yaml.MappingNode {
		return "", fmt.Errorf("`retarget` must be a mapping")
	}
	kept := make([]*yaml.Node, 0, len(mapping.Content)+2)
	for index := 0; index+1 < len(mapping.Content); index += 2 {
		if ruleText(mapping.Content[index].Value) != key {
			kept = append(kept, mapping.Content[index], mapping.Content[index+1])
		}
	}
	if target != "" {
		kept = append(kept, scalar(key), scalar(target))
	}
	mapping.Content = kept
	mapping.Style = 0
	return encodeLayer(document)
}

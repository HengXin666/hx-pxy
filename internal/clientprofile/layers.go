package clientprofile

import (
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

// The enhancement layers follow Clash Verge Rev: a merge layer deep merges
// mappings and replaces everything else, after its prepend-/append- keys
// splice the three lists; a rules, proxies or groups layer is a
// {prepend, append, delete} sequence edit. A rules layer may also carry
// `retarget` (rule_target.go), which Clash Verge ignores.

// mergeListKeys maps each merge special key to the list it edits and whether
// it goes in front.
var mergeListKeys = []struct {
	key     string
	target  string
	prepend bool
}{
	{"prepend-rules", "rules", true},
	{"append-rules", "rules", false},
	{"prepend-proxies", "proxies", true},
	{"append-proxies", "proxies", false},
	{"prepend-proxy-groups", "proxy-groups", true},
	{"append-proxy-groups", "proxy-groups", false},
}

// ParseConfig decodes a Clash YAML document. An empty document is an empty
// mapping; anything that is not a mapping is an error.
func ParseConfig(content []byte) (map[string]any, error) {
	var decoded any
	if err := yaml.Unmarshal(content, &decoded); err != nil {
		return nil, fmt.Errorf("parse YAML: %w", err)
	}
	if decoded == nil {
		return map[string]any{}, nil
	}
	config, ok := normalize(decoded).(map[string]any)
	if !ok {
		return nil, fmt.Errorf("YAML document must be a mapping")
	}
	return config, nil
}

// normalize turns every map[any]any that yaml may produce into
// map[string]any so later layers and the JSON bridge see one shape.
func normalize(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		for key, item := range typed {
			typed[key] = normalize(item)
		}
		return typed
	case map[any]any:
		converted := make(map[string]any, len(typed))
		for key, item := range typed {
			converted[fmt.Sprint(key)] = normalize(item)
		}
		return converted
	case []any:
		for index, item := range typed {
			typed[index] = normalize(item)
		}
		return typed
	default:
		return value
	}
}

// ApplyMerge applies one merge layer to config in place.
func ApplyMerge(config map[string]any, layer map[string]any) {
	rest := make(map[string]any, len(layer))
	for key, value := range layer {
		rest[key] = value
	}
	for _, special := range mergeListKeys {
		value, exists := rest[special.key]
		if !exists {
			continue
		}
		delete(rest, special.key)
		items := asList(value)
		current := asList(config[special.target])
		switch {
		case special.prepend:
			config[special.target] = append(append([]any{}, items...), current...)
		case special.target == "rules":
			// Appended rules go before the final MATCH like a rules layer's
			// append; after it they could never match.
			ApplyRules(config, SeqLayer{Append: items})
		default:
			config[special.target] = append(append([]any{}, current...), items...)
		}
	}
	deepMerge(config, rest)
}

func deepMerge(target, source map[string]any) {
	for key, value := range source {
		sourceMap, sourceIsMap := value.(map[string]any)
		targetMap, targetIsMap := target[key].(map[string]any)
		if sourceIsMap && targetIsMap {
			deepMerge(targetMap, sourceMap)
			continue
		}
		target[key] = value
	}
}

// SeqLayer is a rules, proxies or groups layer.
type SeqLayer struct {
	Prepend []any
	Append  []any
	Delete  []any
}

func parseSeqLayer(layer map[string]any) SeqLayer {
	return SeqLayer{
		Prepend: asList(layer["prepend"]),
		Append:  asList(layer["append"]),
		Delete:  asList(layer["delete"]),
	}
}

// ApplyRules edits the rule list: delete drops entries identical to a delete
// item, prepend goes first, and append goes before the final MATCH so it is
// reachable.
func ApplyRules(config map[string]any, layer SeqLayer) {
	deleted := make(map[string]struct{}, len(layer.Delete))
	for _, item := range layer.Delete {
		deleted[ruleText(item)] = struct{}{}
	}
	kept := make([]any, 0)
	for _, rule := range asList(config["rules"]) {
		if _, drop := deleted[ruleText(rule)]; drop {
			continue
		}
		kept = append(kept, rule)
	}
	tail := []any(nil)
	if len(kept) > 0 && isMatchRule(kept[len(kept)-1]) {
		tail = kept[len(kept)-1:]
		kept = kept[:len(kept)-1]
	}
	result := make([]any, 0, len(layer.Prepend)+len(kept)+len(layer.Append)+len(tail))
	result = append(result, layer.Prepend...)
	result = append(result, kept...)
	result = append(result, layer.Append...)
	result = append(result, tail...)
	config["rules"] = result
}

// ApplyNamed edits proxies or proxy-groups: delete drops entries by name and
// removes the deleted names from every group's member list, so no group
// keeps pointing at something that is gone.
func ApplyNamed(config map[string]any, key string, layer SeqLayer) {
	deleted := make(map[string]struct{}, len(layer.Delete))
	for _, item := range layer.Delete {
		if name := itemName(item); name != "" {
			deleted[name] = struct{}{}
		}
	}
	kept := make([]any, 0)
	for _, entry := range asList(config[key]) {
		if _, drop := deleted[itemName(entry)]; drop {
			continue
		}
		kept = append(kept, entry)
	}
	result := make([]any, 0, len(layer.Prepend)+len(kept)+len(layer.Append))
	result = append(result, layer.Prepend...)
	result = append(result, kept...)
	result = append(result, layer.Append...)
	config[key] = result
	if len(deleted) > 0 {
		pruneGroupMembers(config, deleted)
	}
}

func pruneGroupMembers(config map[string]any, deleted map[string]struct{}) {
	for _, entry := range asList(config["proxy-groups"]) {
		group, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		members, ok := group["proxies"].([]any)
		if !ok {
			continue
		}
		kept := make([]any, 0, len(members))
		for _, member := range members {
			if _, drop := deleted[fmt.Sprint(member)]; drop {
				continue
			}
			kept = append(kept, member)
		}
		group["proxies"] = kept
	}
}

func asList(value any) []any {
	switch typed := value.(type) {
	case []any:
		return typed
	case nil:
		return nil
	default:
		return []any{typed}
	}
}

func itemName(item any) string {
	switch typed := item.(type) {
	case map[string]any:
		return strings.TrimSpace(fmt.Sprint(typed["name"]))
	case string:
		return strings.TrimSpace(typed)
	}
	return ""
}

// ruleText is the comparison form of a rule: Clash rules are strings, and a
// rule written with spaces after commas is the same rule.
func ruleText(rule any) string {
	text := strings.TrimSpace(fmt.Sprint(rule))
	parts := strings.Split(text, ",")
	for index, part := range parts {
		parts[index] = strings.TrimSpace(part)
	}
	return strings.Join(parts, ",")
}

func isMatchRule(rule any) bool {
	head, _, _ := strings.Cut(ruleText(rule), ",")
	head = strings.ToUpper(head)
	return head == "MATCH" || head == "FINAL"
}

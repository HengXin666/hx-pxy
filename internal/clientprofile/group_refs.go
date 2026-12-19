package clientprofile

import (
	"bytes"
	"fmt"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// GroupReferences lists what in a compiled config still names group: rules
// (any field after the rule type, which covers MATCH, RULE-SET, logical
// rules and their options), sub-rules, other groups' members, proxies'
// dialer-proxy and listeners' proxy. Order: rules first, as configured.
func GroupReferences(config map[string]any, group string) []GroupReference {
	var refs []GroupReference
	for _, rule := range asList(config["rules"]) {
		if ruleNames(rule, group) {
			refs = append(refs, GroupReference{Kind: "rule", Name: ruleText(rule)})
		}
	}
	if subRules, ok := config["sub-rules"].(map[string]any); ok {
		names := sortedKeys(subRules)
		for _, sub := range names {
			for _, rule := range asList(subRules[sub]) {
				if ruleNames(rule, group) {
					refs = append(refs, GroupReference{Kind: "sub-rule", Name: sub + ": " + ruleText(rule)})
				}
			}
		}
	}
	for _, entry := range asList(config["proxy-groups"]) {
		other, ok := entry.(map[string]any)
		if !ok || itemName(other) == group {
			continue
		}
		for _, member := range asList(other["proxies"]) {
			if strings.TrimSpace(fmt.Sprint(member)) == group {
				refs = append(refs, GroupReference{Kind: "group", Name: itemName(other)})
				break
			}
		}
	}
	for _, entry := range asList(config["proxies"]) {
		if proxy, ok := entry.(map[string]any); ok && strings.TrimSpace(fmt.Sprint(proxy["dialer-proxy"])) == group {
			refs = append(refs, GroupReference{Kind: "proxy", Name: itemName(proxy)})
		}
	}
	for _, entry := range asList(config["listeners"]) {
		if listener, ok := entry.(map[string]any); ok && strings.TrimSpace(fmt.Sprint(listener["proxy"])) == group {
			refs = append(refs, GroupReference{Kind: "listener", Name: itemName(listener)})
		}
	}
	return refs
}

func ruleNames(rule any, group string) bool {
	fields := strings.Split(ruleText(rule), ",")
	for _, field := range fields[1:] {
		if strings.TrimSpace(field) == group {
			return true
		}
	}
	return false
}

func sortedKeys(values map[string]any) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// addSeqDelete adds name to the `delete` list of a rules / proxies / groups
// layer, keeping the rest of the text (comments included) as written.
func addSeqDelete(content, name string) (string, error) {
	var document yaml.Node
	if err := yaml.Unmarshal([]byte(content), &document); err != nil {
		return "", fmt.Errorf("parse YAML: %w", err)
	}
	if document.Kind == 0 || len(document.Content) == 0 {
		document = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode, Tag: "!!map"}}}
	}
	root := document.Content[0]
	if root.Kind != yaml.MappingNode {
		return "", fmt.Errorf("layer must be a mapping")
	}
	var list *yaml.Node
	for index := 0; index+1 < len(root.Content); index += 2 {
		if root.Content[index].Value == "delete" {
			list = root.Content[index+1]
		}
	}
	if list == nil {
		list = &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		root.Content = append(root.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "delete"}, list)
	}
	if list.Kind == yaml.ScalarNode && (list.Tag == "!!null" || list.Value == "") {
		*list = yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	}
	if list.Kind != yaml.SequenceNode {
		return "", fmt.Errorf("`delete` must be a list")
	}
	for _, item := range list.Content {
		if strings.TrimSpace(item.Value) == name {
			return content, nil
		}
	}
	list.Style = 0 // block style, one name per line
	list.Content = append(list.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: name})
	var out bytes.Buffer
	encoder := yaml.NewEncoder(&out)
	encoder.SetIndent(2)
	if err := encoder.Encode(&document); err != nil {
		return "", err
	}
	if err := encoder.Close(); err != nil {
		return "", err
	}
	return out.String(), nil
}

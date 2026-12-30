package clientprofile

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// SourceFormatClash is the sourceFormat of a profile stored as it was
// downloaded or pasted: a Clash / Mihomo document with its own groups or rules.
const SourceFormatClash = "clash"

// Names of the two groups a converted profile gets. Every rule that is not
// direct goes to DefaultSelectGroup, like a subconverter's default template.
const (
	DefaultSelectGroup = "节点选择"
	DefaultAutoGroup   = "自动选择"
	defaultTestURL     = "https://www.gstatic.com/generate_204"
)

// DefaultRules is the rule table of a converted profile: LAN and mainland
// China direct, everything else through DefaultSelectGroup. GEOSITE / GEOIP
// read the geo data the daemon seeds next to the runtime config.
var DefaultRules = []string{
	"GEOSITE,private,DIRECT",
	"GEOIP,private,DIRECT,no-resolve",
	"GEOSITE,cn,DIRECT",
	"GEOIP,CN,DIRECT,no-resolve",
	"MATCH," + DefaultSelectGroup,
}

// convertedHeader starts the stored text of a converted profile, so a list
// of profiles can report its source without parsing every document.
const convertedHeader = "# hx-pxy: converted from "

// NodeConverter turns a node list in a format the subscription parser knows
// (share URIs, base64, sing-box JSON) into named Mihomo proxy entries. It
// lives with the data plane, which owns the Mihomo field mapping.
type NodeConverter interface {
	ConvertNodes(content []byte) (ConvertedNodes, error)
}

// ConvertedNodes is one conversion: the detected format, the proxies, and
// how many entries could not be converted.
type ConvertedNodes struct {
	Format  string
	Proxies []map[string]any
	Skipped int
}

// WithNodeConverter lets profiles that are not complete Clash documents be
// stored as one (convert.go).
func WithNodeConverter(converter NodeConverter) Option {
	return func(s *Service) { s.nodeConverter = converter }
}

// prepareContent is the content a profile stores. A document with its own
// proxy groups or rules, or with no nodes at all, is kept as it is. A node
// list becomes a Clash document with DefaultSelectGroup, DefaultAutoGroup and
// DefaultRules, so selecting it routes like any airport subscription.
/*
不是完整 Clash 配置的订阅 (base64 / 分享链接 / sing-box / 只有 proxies) 转成带默认组和规则的文档
.agents/notes/implemented/feature/2026-12-29-convert-node-list-profiles.md
*/
func (s *Service) prepareContent(content []byte) ([]byte, error) {
	config, parseErr := parseProfile(content)
	if parseErr == nil {
		if !isNodeOnly(config) {
			return content, nil
		}
		if proxies := asList(config["proxies"]); len(proxies) > 0 {
			config["proxies"] = proxies
			return encodeConverted(config, "clash-proxies", 0)
		}
	}
	if s.nodeConverter == nil {
		if parseErr != nil {
			return nil, compileFailed(parseErr)
		}
		return content, nil
	}
	converted, err := s.nodeConverter.ConvertNodes(content)
	if err != nil {
		if parseErr != nil {
			return nil, compileFailed(fmt.Errorf("%w (not a Clash document: %v; nor a node list: %v)", errNotSubscription, parseErr, err))
		}
		return nil, compileFailed(fmt.Errorf("node list: %w", err))
	}
	if len(converted.Proxies) == 0 {
		return nil, compileFailed(fmt.Errorf("订阅里没有能用的节点: %d 个节点的协议或参数不认识 (%s subscription has no usable node)", converted.Skipped, converted.Format))
	}
	proxies := make([]any, 0, len(converted.Proxies))
	for _, proxy := range converted.Proxies {
		proxies = append(proxies, proxy)
	}
	return encodeConverted(map[string]any{"proxies": proxies}, converted.Format, converted.Skipped)
}

// isNodeOnly: no proxy groups, no rules, no proxy providers, but nodes in
// some shape (Clash proxies or sing-box outbounds).
func isNodeOnly(config map[string]any) bool {
	for _, key := range []string{"proxy-groups", "rules", "proxy-providers", "rule-providers"} {
		if _, ok := config[key]; ok {
			return false
		}
	}
	return len(asList(config["proxies"])) > 0 || len(asList(config["outbounds"])) > 0
}

// encodeConverted names the proxies uniquely, adds the default groups and
// rules, and encodes the document with the converted header.
func encodeConverted(config map[string]any, format string, skipped int) ([]byte, error) {
	proxies := asList(config["proxies"])
	names := uniqueProxyNames(proxies)
	members := make([]any, 0, len(names)+2)
	members = append(members, DefaultAutoGroup)
	auto := make([]any, 0, len(names))
	for _, name := range names {
		members = append(members, name)
		auto = append(auto, name)
	}
	members = append(members, "DIRECT")
	config["proxy-groups"] = []any{
		map[string]any{"name": DefaultSelectGroup, "type": "select", "proxies": members},
		map[string]any{"name": DefaultAutoGroup, "type": "url-test", "proxies": auto,
			"url": defaultTestURL, "interval": 300, "tolerance": 50, "lazy": true},
	}
	rules := make([]any, 0, len(DefaultRules))
	for _, rule := range DefaultRules {
		rules = append(rules, rule)
	}
	config["rules"] = rules
	delete(config, "outbounds")
	encoded, err := yaml.Marshal(config)
	if err != nil {
		return nil, compileFailed(fmt.Errorf("encode converted profile: %w", err))
	}
	header := convertedHeader + format + ", " + strconv.Itoa(len(names)) + " nodes"
	if skipped > 0 {
		header += ", " + strconv.Itoa(skipped) + " skipped"
	}
	return append([]byte(header+"\n"), encoded...), nil
}

// uniqueProxyNames gives every proxy a name no other proxy, default group or
// built-in policy uses, renaming later duplicates "<name> 2", "<name> 3".
func uniqueProxyNames(proxies []any) []string {
	taken := map[string]struct{}{DefaultSelectGroup: {}, DefaultAutoGroup: {}, "DIRECT": {}, "REJECT": {}, "REJECT-DROP": {}, "PASS": {}, "COMPATIBLE": {}, "GLOBAL": {}}
	names := make([]string, 0, len(proxies))
	for index, entry := range proxies {
		proxy, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		base := strings.TrimSpace(fmt.Sprint(proxy["name"]))
		if proxy["name"] == nil || base == "" {
			base = "node " + strconv.Itoa(index+1)
		}
		name := base
		for suffix := 2; ; suffix++ {
			if _, used := taken[name]; !used {
				break
			}
			name = base + " " + strconv.Itoa(suffix)
		}
		taken[name] = struct{}{}
		proxy["name"] = name
		names = append(names, name)
	}
	return names
}

// SourceFormatOf reports where stored profile content came from: the
// converted header's format, or SourceFormatClash.
func SourceFormatOf(content []byte) string {
	if !bytes.HasPrefix(content, []byte(convertedHeader)) {
		return SourceFormatClash
	}
	line, _, _ := bytes.Cut(content[len(convertedHeader):], []byte("\n"))
	format, _, _ := strings.Cut(string(line), ",")
	return strings.TrimSpace(format)
}

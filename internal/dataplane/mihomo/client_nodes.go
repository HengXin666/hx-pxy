package mihomo

import (
	"github.com/HengXin666/hx-pxy/internal/clientprofile"
	"github.com/HengXin666/hx-pxy/internal/nodeparse"
)

// ClientNodeConverter converts a node-list subscription for a client
// profile with the same parser and field mapping the server's node pool
// uses, so a share URI means one thing everywhere (AGENTS.md §3).
type ClientNodeConverter struct{}

/*
不是完整 Clash 配置的订阅 (base64 / 分享链接 / sing-box / 只有 proxies) 转成带默认组和规则的文档
.agents/notes/implemented/feature/2026-12-29-convert-node-list-profiles.md
*/
func (ClientNodeConverter) ConvertNodes(content []byte) (clientprofile.ConvertedNodes, error) {
	result, err := nodeparse.Parse(content)
	if err != nil {
		return clientprofile.ConvertedNodes{}, err
	}
	converted := clientprofile.ConvertedNodes{
		Format:  result.DetectedFormat,
		Proxies: make([]map[string]any, 0, len(result.Nodes)),
		Skipped: len(result.Failures),
	}
	for _, node := range result.Nodes {
		proxy, err := convertNodeConfig(node.Canonical)
		if err != nil {
			converted.Skipped++
			continue
		}
		proxy["name"] = node.DisplayName
		converted.Proxies = append(converted.Proxies, proxy)
	}
	return converted, nil
}

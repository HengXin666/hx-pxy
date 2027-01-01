package clientprofile

import "strings"

// placeholderWords are what subscriptions write into the name of an info
// entry (traffic left, expiry, the next reset, the provider's site): a
// proxy that only carries text and is no exit to pick or test.
var placeholderWords = []string{
	"剩余流量", "已用流量", "流量重置", "重置剩余", "下次重置", "套餐到期", "到期时间", "过期时间", "有效期",
	"官网", "官方网址", "最新网址", "订阅地址",
	"expire", "traffic left", "remaining traffic", "next reset",
}

// PlaceholderNode is true for a subscription's info entry such as
// "剩余流量: 356.36 GB" or "套餐到期: 2027-04-03".
/*
客户端文档写显式 GLOBAL: 订阅组, 出口组 (整组), 订阅节点; 不放服务端 hx-node 与占位节点
.agents/notes/implemented/feature/2027-01-01-client-global-slim.md
*/
func PlaceholderNode(name string) bool {
	lower := strings.ToLower(name)
	for _, word := range placeholderWords {
		if strings.Contains(lower, word) {
			return true
		}
	}
	return false
}

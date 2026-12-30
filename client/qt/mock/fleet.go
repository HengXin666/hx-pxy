package main

import "fmt"

// addFleet grows the profile to the owner's shape for the 节点看板 shots (-fleet): seventeen groups, region groups
// of subscription nodes beside the scraped pool, a residential exit group and groups made of groups.
func (s *server) addFleet() {
	add := func(name, typ string, delay int, alive bool) string {
		s.nodes[name] = &node{Name: name, Type: typ, UDP: typ != "http", Delay: delay, Alive: alive}
		if !alive {
			s.nodes[name].Delay = 0
		}
		return name
	}
	region := func(flag, country string, cities []string, n int, typ string, base int) []string {
		out := make([]string, 0, n)
		for i := 0; i < n; i++ {
			city := cities[i%len(cities)]
			out = append(out, add(fmt.Sprintf("%s %s %s %02d | IEPL", flag, country, city, i/len(cities)+1), typ, base+(i*37)%180, i%9 != 4))
		}
		return out
	}
	us := region("🇺🇸", "美国", []string{"洛杉矶", "圣何塞", "西雅图", "纽约", "达拉斯"}, 120, "vless", 140)
	hk := region("🇭🇰", "香港", []string{"HKT", "HGC", "CMI"}, 90, "trojan", 30)
	jp := region("🇯🇵", "日本", []string{"东京", "大阪"}, 70, "vmess", 60)
	sg := region("🇸🇬", "新加坡", []string{"Equinix", "DO"}, 40, "hysteria2", 70)
	home := make([]string, 0, 12)
	for i, city := range []string{"广州电信", "上海移动", "北京联通", "深圳电信", "杭州电信", "成都移动", "洛杉矶 Spectrum", "东京 NURO", "香港 HKBN", "新加坡 Singtel", "首尔 KT", "台北 中华"} {
		home = append(home, add("🏠 家宽 "+city, "socks5", 40+i*23, i != 5))
	}
	groups := []*group{
		{Name: "🇺🇸 美国节点", Type: "url-test", Now: us[0], All: us},
		{Name: "🇭🇰 香港节点", Type: "url-test", Now: hk[1], All: hk},
		{Name: "🇯🇵 日本节点", Type: "url-test", Now: jp[0], All: jp},
		{Name: "🇸🇬 狮城节点", Type: "fallback", Now: sg[0], All: sg},
		{Name: "🏠 家宽出口", Type: "select", Now: home[0], All: home},
		{Name: "🤖 OpenAI", Type: "select", Now: "🇺🇸 美国节点", All: append([]string{"🇺🇸 美国节点", "🇯🇵 日本节点"}, us[:8]...)},
		{Name: "📲 Telegram", Type: "select", Now: "🇸🇬 狮城节点", All: []string{"🇸🇬 狮城节点", "🇭🇰 香港节点", "良心云"}},
	}
	members := append(append(append(append(append([]string{}, us...), hk...), jp...), sg...), home...)
	at := len(s.groups) // before GLOBAL, which stays last and takes every new member
	for i, g := range s.groups {
		if g.Name == "GLOBAL" {
			at = i
			g.All = append(g.All, members...)
		}
	}
	s.groups = append(s.groups[:at], append(groups, s.groups[at:]...)...)
}

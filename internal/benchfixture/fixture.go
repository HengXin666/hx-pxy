// Package benchfixture builds the owner's profile shape (issue #159: 6739
// nodes in 17 groups) for benchmarks: the Clash profile a subscription
// downloads and the Mihomo `GET /proxies` answer for the compiled document.
// Deterministic, so every package benchmarks the same data.
package benchfixture

import (
	"encoding/json"
	"fmt"
	"strings"
)

const (
	Nodes  = 6739
	Groups = 17
	// History is how many delay samples Mihomo keeps per proxy (its default).
	History = 10
)

var regions = []string{"香港", "台湾", "日本", "新加坡", "美国", "韩国", "英国", "德国", "法国", "加拿大", "澳大利亚", "俄罗斯", "印度", "土耳其", "巴西"}

// GroupNames is the profile's group order: one selector over everything,
// one url-test over every node, then one selector per region.
func GroupNames() []string {
	names := []string{"节点选择", "自动选择"}
	for _, region := range regions {
		names = append(names, region+"节点")
	}
	return names
}

// NodeName is node i's name, as a subscription spells it.
func NodeName(i int) string {
	return fmt.Sprintf("%s %04d | 专线 x1.5", regions[i%len(regions)], i)
}

func nodeType(i int) string { return [...]string{"vless", "trojan", "ss", "vmess"}[i%4] }

func groupMembers() [][]string {
	nodes := make([]string, Nodes)
	byRegion := make([][]string, len(regions))
	for i := range nodes {
		nodes[i] = NodeName(i)
		byRegion[i%len(regions)] = append(byRegion[i%len(regions)], nodes[i])
	}
	names := GroupNames()
	members := [][]string{append(append([]string{}, names[1:]...), nodes...), nodes}
	return append(members, byRegion...)
}

// Profile is the Clash YAML a subscription refresh downloads.
func Profile() []byte {
	var out strings.Builder
	out.WriteString("mixed-port: 7890\nmode: rule\nproxies:\n")
	for i := range Nodes {
		name := NodeName(i)
		server := fmt.Sprintf("n%04d.example.com", i)
		switch nodeType(i) {
		case "vless":
			fmt.Fprintf(&out, "  - {name: '%s', type: vless, server: %s, port: 443, uuid: 11111111-1111-1111-1111-%012d, tls: true, network: ws, ws-opts: {path: /ws}, udp: true}\n", name, server, i)
		case "trojan":
			fmt.Fprintf(&out, "  - {name: '%s', type: trojan, server: %s, port: 443, password: p%06d, sni: %s, udp: true}\n", name, server, i, server)
		case "ss":
			fmt.Fprintf(&out, "  - {name: '%s', type: ss, server: %s, port: 8388, cipher: aes-128-gcm, password: p%06d, udp: true}\n", name, server, i)
		default:
			fmt.Fprintf(&out, "  - {name: '%s', type: vmess, server: %s, port: 443, uuid: 22222222-2222-2222-2222-%012d, alterId: 0, cipher: auto, tls: true}\n", name, server, i)
		}
	}
	out.WriteString("proxy-groups:\n")
	for index, name := range GroupNames() {
		kind := "select"
		extra := ""
		if index == 1 {
			kind, extra = "url-test", ", url: 'https://www.gstatic.com/generate_204', interval: 300"
		}
		fmt.Fprintf(&out, "  - name: '%s'\n    type: %s%s\n    proxies:\n", name, kind, strings.ReplaceAll(extra, ", ", "\n    "))
		for _, member := range groupMembers()[index] {
			fmt.Fprintf(&out, "      - '%s'\n", member)
		}
	}
	out.WriteString("rules:\n  - DOMAIN-SUFFIX,example.com,节点选择\n  - MATCH,节点选择\n")
	return []byte(out.String())
}

type sample struct {
	Time  string `json:"time"`
	Delay int    `json:"delay"`
}

type proxy struct {
	Alive          bool              `json:"alive"`
	All            []string          `json:"all,omitempty"`
	DialerProxy    string            `json:"dialer-proxy"`
	ExpectedStatus string            `json:"expectedStatus,omitempty"`
	Extra          map[string]string `json:"extra"`
	Hidden         bool              `json:"hidden"`
	History        []sample          `json:"history"`
	Icon           string            `json:"icon"`
	ID             string            `json:"id"`
	Interface      string            `json:"interface"`
	MPTCP          bool              `json:"mptcp"`
	Name           string            `json:"name"`
	Now            string            `json:"now,omitempty"`
	Prefer         string            `json:"prefer"`
	RoutingMark    int               `json:"routing-mark"`
	SMUX           bool              `json:"smux"`
	TFO            bool              `json:"tfo"`
	TestURL        string            `json:"testUrl,omitempty"`
	Type           string            `json:"type"`
	UDP            bool              `json:"udp"`
	UOT            bool              `json:"uot"`
	XUDP           bool              `json:"xudp"`
}

func history(seed, last int) []sample {
	out := make([]sample, History)
	for i := range out {
		out[i] = sample{Time: fmt.Sprintf("2026-12-29T10:%02d:00.123456789+08:00", i), Delay: 40 + (seed*7+i*13)%400}
	}
	out[History-1].Delay = last
	return out
}

// Proxies is Mihomo's `GET /proxies` answer. Version v moves the last delay
// of one node, so consecutive versions differ by one member's delay, the
// change a single URL test makes.
func Proxies(version int) []byte {
	mihomoType := map[string]string{"vless": "Vless", "trojan": "Trojan", "ss": "Shadowsocks", "vmess": "Vmess"}
	proxies := make(map[string]proxy, Nodes+Groups+3)
	moved := version % Nodes
	for i := range Nodes {
		last := 40 + (i*31)%400
		if i == moved {
			last = 1000 + version
		}
		name := NodeName(i)
		proxies[name] = proxy{Alive: true, Extra: map[string]string{}, History: history(i, last), Name: name, Type: mihomoType[nodeType(i)], UDP: true, XUDP: true}
	}
	members := groupMembers()
	names := GroupNames()
	for index, name := range names {
		kind := "Selector"
		if index == 1 {
			kind = "URLTest"
		}
		proxies[name] = proxy{Alive: true, All: members[index], Extra: map[string]string{}, ExpectedStatus: "*", History: []sample{}, Name: name, Now: members[index][0], TestURL: "https://www.gstatic.com/generate_204", Type: kind}
	}
	global := append(append([]string{"DIRECT", "REJECT"}, names...), members[1]...)
	proxies["GLOBAL"] = proxy{Alive: true, All: global, Extra: map[string]string{}, History: []sample{}, Name: "GLOBAL", Now: names[0], Type: "Selector"}
	for _, builtin := range []string{"DIRECT", "REJECT"} {
		proxies[builtin] = proxy{Alive: true, Extra: map[string]string{}, History: []sample{}, Name: builtin, Type: map[string]string{"DIRECT": "Direct", "REJECT": "Reject"}[builtin], UDP: true}
	}
	body, err := json.Marshal(map[string]any{"proxies": proxies})
	if err != nil {
		panic(err)
	}
	return body
}

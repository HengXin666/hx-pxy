// mockserver: hx-pxy client profile API (docs/CLIENT_API.md) in memory, for developing and screenshotting the Qt client.
// Standard library only (the terminal WebSocket is a minimal RFC 6455 server in terminal.go). Run: go run ./client/qt/mock [-addr 127.0.0.1:19390] [-token-file path] [-foreign-tun] [-tun-reason no_capability]
// Files: main.go (types, seed), state.go (events, views), http.go (plumbing, core routes), profiles.go, groups.go,
// board.go (节点看板, /usage), tests.go (real latency, 优选, speed test), rules.go (grouped rules, providers), group_edit.go (hide / delete groups, traffic split),
// forwards.go (SSH port forwards and the systemd adoption).
package main

import (
	"crypto/rand"
	"encoding/hex"
	"flag"
	"fmt"
	"github.com/HengXin666/hx-pxy/internal/listener"
	"log"
	mrand "math/rand"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type obj = map[string]any

type node struct {
	Name  string `json:"name"`
	Type  string `json:"type"`
	UDP   bool   `json:"udp"`
	Delay int    `json:"delay"`
	Alive bool   `json:"alive"`
}

type group struct {
	Name   string   `json:"name"`
	Type   string   `json:"type"`
	Now    string   `json:"now"`
	Hidden bool     `json:"hidden"`
	Icon   string   `json:"icon"`
	All    []string `json:"-"`
}

type conn struct {
	ID          string   `json:"id"`
	Host        string   `json:"host"`
	Destination string   `json:"destination"`
	Network     string   `json:"network"`
	Process     string   `json:"process"`
	Rule        string   `json:"rule"`
	RulePayload string   `json:"rulePayload"`
	Chains      []string `json:"chains"`
	Inbound     string   `json:"inbound,omitempty"`
	InboundType string   `json:"inboundType,omitempty"`
	InboundPort int      `json:"inboundPort,omitempty"`
	Upload      int64    `json:"upload"`
	Download    int64    `json:"download"`
	UpSpeed     int64    `json:"upSpeed"`
	DownSpeed   int64    `json:"downSpeed"`
	Start       string   `json:"start"`
}

type profile struct {
	ID                string `json:"id"`
	Name              string `json:"name"`
	Type              string `json:"type"`
	URLMasked         string `json:"urlMasked,omitempty"`
	UpdatedAt         string `json:"updatedAt"`
	AutoUpdateMinutes int    `json:"autoUpdateMinutes"`
	Usage             *obj   `json:"usage,omitempty"`
	LastError         string `json:"lastError"`
	content           string
}

type server struct {
	mu        sync.Mutex
	terminals *terminals
	token     string
	tokenFile string // advertised in system/info mcp, like hx-pxyd for a local caller
	revision  uint64
	mode      string
	tun       bool
	sysProxy  bool
	foreign   []string
	active    string
	profiles  []*profile
	nextID    int
	enh       map[string]string
	nodes     map[string]*node
	groups    []*group
	conns     []*conn
	connSeq   int
	upTotal   int64
	downTotal int64
	rules     []obj
	imported  bool
	target    int
	subs      map[chan [2]string]map[string]bool
	deltas    map[chan [2]string]*deltaStream
	tunReason string
	version   string     // system/info version (-version)
	schemaNew bool       // system/info schema_newer (-schema-newer)
	probe     sync.Mutex // one real latency / speed test at a time, like hx-pxyd
	providers []obj
	lastUp    int64
	lastDown  int64
	hidden    map[string][]string // profile id -> hidden group names
	pool      *pool               // /api/v1 server routes (节点, 出口)
	relay     *relay              // /api/v1 server routes (中转)
	remotes   *remotes            // /api/v1/remotes (服务器) and the passthrough
	forwards  *forwards           // /api/v1/client/forwards (端口映射)
	// keepOnSwitch is closeOnSwitch off (the zero value is the daemon's default: on)
	keepOnSwitch bool
	// switchClose is the mode of PUT /close-on-switch (#261); empty reads as the default smart
	switchClose string
	// auditKeys: which /ip-audit/keys are set (ip_audit.go); nil until first read
	auditKeys map[string]bool
	// allowPCDN is blockPCDN off (zero value: the daemon's default, on)
	allowPCDN bool
	diag      sync.Mutex // one diagnosis at a time, like hx-pxyd
	// checkupRepaired: 修复 cleared the faked failing subscription (checkup.go)
	checkupRepaired bool
	// pinsRepinned: 修复 (repin_listeners) moved the listeners pinned to retired nodes (checkup.go)
	pinsRepinned bool
	// strict mode (PUT /strict-mode, leak.go): stored like hx-pxyd, read by the leak check
	strict     bool
	strictIPv6 string
	// repinRows: the 改钉预览 plan still left (repin.go); nil until first read
	repinRows []listener.Repin
	// service is the service role (CLIENT.md §18); the zero value is the desktop proxy
	service bool
	board   *boardState // 节点看板 tags and disabled nodes (board.go)
	// topoData: retargeted rules and the user's node groups (topology.go); nil until first used
	topoData *topoState
}

const prefix = "/api/v1/client"

func main() {
	addr := flag.String("addr", "127.0.0.1:19390", "listen address (default 19390, clear of a real hx-pxyd on 19090; point the client at it with HX_PXY_URL)")
	tokenFile := flag.String("token-file", "/tmp/hx-pxy-mock/client-token", "where to write the bearer token")
	foreign := flag.Bool("foreign-tun", false, "pretend a foreign TUN (Clash Verge) is present")
	tunReason := flag.String("tun-reason", "", "pretend the TUN is unavailable for this reason (no_capability)")
	nconn := flag.Int("connections", 2000, "number of fake live connections")
	poolSize := flag.Int("pool", 0, "add this many (mostly dead) scraped nodes, split over three pool sources (-pool 75000, the owner's inventory)")
	version := flag.String("version", "mock", "system/info version (client-v9.9.9: a daemon newer than the client)")
	schemaNewer := flag.Bool("schema-newer", false, "pretend the database is newer than the daemon (read-only safe mode)")
	bigGroup := flag.Int("big-group", 0, "put a select group with this many members first (a scraped pool in the profile)")
	fleet := flag.Bool("fleet", false, "grow to the owner's seventeen groups: region, residential and app groups (fleet.go)")
	flag.Parse()
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	s := &server{token: hex.EncodeToString(b), mode: "rule", sysProxy: true, enh: map[string]string{},
		nodes: map[string]*node{}, subs: map[chan [2]string]map[string]bool{}, deltas: map[chan [2]string]*deltaStream{},
		hidden: map[string][]string{"p_1": {"CF-Tunnel"}}, pool: newPool(), relay: newRelay(), remotes: newRemotes(), forwards: newForwards(), terminals: newTerminals()}
	if *foreign {
		s.foreign = []string{"Meta"}
	}
	s.tunReason = *tunReason
	s.version, s.schemaNew = *version, *schemaNewer
	s.tokenFile = *tokenFile
	_ = os.MkdirAll(filepath.Dir(*tokenFile), 0o700)
	if err := os.WriteFile(*tokenFile, []byte(s.token+"\n"), 0o600); err != nil {
		log.Fatal(err)
	}
	s.seed(*nconn)
	if *poolSize > 0 {
		s.pool.addPool(*poolSize)
	}
	if *bigGroup > 0 {
		s.addBigGroup(*bigGroup)
	}
	if *fleet {
		s.addFleet()
	}
	go s.tick()
	mux := http.NewServeMux()
	s.routes(mux)
	log.Printf("mock hx-pxyd on http://%s%s, token in %s", *addr, prefix, *tokenFile)
	log.Fatal(http.ListenAndServe(*addr, s.auth(mux)))
}

// addBigGroup puts "hx-probe" with n members (two thirds dead) first and adds them to GLOBAL, the shape that made
// 代理 build a tile per member (-big-group 6000, the owner's GLOBAL has 6291).
func (s *server) addBigGroup(n int) {
	members := make([]string, 0, n)
	for i := 0; i < n; i++ {
		name := fmt.Sprintf("probe-%04d 198.51.100.%d:%d", i, i%250, 1080+i%900)
		s.nodes[name] = &node{Name: name, Type: "socks5", Delay: 90 + i%300, Alive: i%3 == 0}
		if i%3 != 0 {
			s.nodes[name].Delay = 0
		}
		members = append(members, name)
	}
	if global := s.find("GLOBAL"); global != nil {
		global.All = append(global.All, members...)
	}
	s.groups = append([]*group{{Name: "hx-probe", Type: "select", Now: members[0], All: members}}, s.groups...)
}

func (s *server) seed(nconn int) {
	add := func(name, typ string) string {
		s.nodes[name] = &node{Name: name, Type: typ, UDP: typ != "http", Delay: 60 + mrand.Intn(400), Alive: true}
		return name
	}
	var lxy []string
	for i := 1; i <= 6; i++ {
		lxy = append(lxy, add(fmt.Sprintf("🇺🇸美国洛杉矶%02d", i), "vless"))
	}
	for i := 1; i <= 5; i++ {
		lxy = append(lxy, add(fmt.Sprintf("🇭🇰香港%02d", i), "trojan"))
	}
	for i := 1; i <= 4; i++ {
		lxy = append(lxy, add(fmt.Sprintf("🇯🇵日本东京%02d", i), "vmess"))
	}
	for i := 1; i <= 3; i++ {
		lxy = append(lxy, add(fmt.Sprintf("🇸🇬新加坡%02d", i), "hysteria2"))
	}
	s.nodes["🇯🇵日本东京04"].Delay, s.nodes["🇯🇵日本东京04"].Alive = 0, false
	// names that exercise font fallback and eliding: flags, CJK, Hangul, Thai, box and arrow symbols, a long one
	intl := []string{add("🇰🇷 서울 01 │ IPLC", "vless"), add("🇹🇭 กรุงเทพ 01", "trojan"), add("🇯🇵 東京 → 大阪 中継 ‖ 2x", "vmess"),
		add("🇩🇪 Frankfurt ‖ 0.5x 超长名称测试节点 用来检查文字溢出与省略号是否正常工作", "hysteria2"), add("🇹🇼 台北 ⚡ 原生", "tuic")}
	wb := []string{add("WB-广州电信", "ss"), add("WB-上海移动", "ss"), add("WB-北京联通", "ss")}
	cf := []string{add("CF-Tunnel-hkg", "vless"), add("CF-Tunnel-sjc", "vless")}
	add("DIRECT", "direct")
	add("REJECT", "reject")
	auto := &group{Name: "自动选择", Type: "url-test", All: lxy}
	auto.Now = "🇭🇰香港02"
	s.groups = []*group{
		{Name: "良心云", Type: "select", Now: lxy[0], All: append([]string{"自动选择"}, lxy...)},
		auto,
		{Name: "CLAUDE", Type: "select", Now: "🇺🇸美国洛杉矶03", All: append([]string{"良心云", "自动选择"}, lxy[:6]...)},
		{Name: "WorkBuddy", Type: "select", Now: wb[0], All: append(wb, "DIRECT")},
		{Name: "🌏 亚太‖多语言 → 测试", Type: "select", Now: intl[0], All: intl},
		{Name: "CF-Tunnel", Type: "fallback", Now: cf[0], All: cf},
		// streaming / AI groups named the way subscriptions do, for the brand marks on 代理 and 规则
		{Name: "🎥 Netflix", Type: "select", Now: lxy[7], All: append([]string{"良心云", "自动选择"}, lxy[6:11]...)},
		{Name: "📹 YouTube", Type: "url-test", Now: lxy[2], All: lxy[:8]},
		{Name: "漏网之鱼", Type: "select", Now: "良心云", All: []string{"良心云", "DIRECT", "自动选择"}},
	}
	var all []string
	for _, g := range s.groups {
		all = append(all, g.Name)
	}
	all = append(append(all, "DIRECT", "REJECT"), lxy...)
	s.groups = append(s.groups, &group{Name: "GLOBAL", Type: "select", Now: "良心云", Hidden: true, All: all})

	usage := obj{"upload": int64(12805313808), "download": int64(211086932053), "total": int64(549755813888), "expire": "2027-01-03T00:00:00Z"}
	usage2 := obj{"upload": int64(805313808), "download": int64(9086932053), "total": int64(107374182400), "expire": "2027-06-30T00:00:00Z"}
	now := time.Now().UTC()
	s.profiles = []*profile{
		{ID: "p_1", Name: "良心云", Type: "remote", URLMasked: "https://sub.liangxin.example/…", UpdatedAt: now.Add(-83 * time.Minute).Format(time.RFC3339), AutoUpdateMinutes: 1440, Usage: &usage, content: "proxies: []\n"},
		{ID: "p_2", Name: "WorkBuddy", Type: "remote", URLMasked: "https://wb.example.cn/api/…", UpdatedAt: now.Add(-26 * time.Hour).Format(time.RFC3339), AutoUpdateMinutes: 720, Usage: &usage2, LastError: "上次刷新失败: 502 Bad Gateway, 保留上一份"},
		{ID: "p_3", Name: "本地测试", Type: "local", UpdatedAt: now.Add(-72 * time.Hour).Format(time.RFC3339), content: "mixed-port: 7897\nproxies: []\n"},
	}
	s.nextID, s.active = 4, "p_1"
	s.enh["global/merge"] = "# 全局 Merge\nprepend-rules:\n  - DOMAIN-SUFFIX,anthropic.com,CLAUDE\n  - DOMAIN-SUFFIX,claude.ai,CLAUDE\n"
	s.enh["global/script"] = "function main(config, profileName) {\n  return config\n}\n"
	s.enh["p_1/rules"] = "prepend:\n  - DOMAIN-SUFFIX,bilibili.com,DIRECT\nappend: []\ndelete: []\n"
	s.target = nconn
	for i := 0; i < nconn; i++ {
		s.conns = append(s.conns, s.newConn())
	}
	s.seedRules()
}

var hosts = []string{"www.google.com", "github.com", "api.anthropic.com", "claude.ai", "www.bilibili.com", "api.github.com",
	"objects.githubusercontent.com", "www.youtube.com", "i.ytimg.com", "discord.com", "telegram.org", "steamcdn-a.akamaihd.net",
	"registry.npmjs.org", "proxy.golang.org", "archlinux.org", "aur.archlinux.org", "copilot-proxy.githubusercontent.com",
	"open.spotify.com", "twitter.com", "pbs.twimg.com", "chat.openai.com", "workbuddy.example.cn", "dns.google", "cdn.jsdelivr.net",
	"www.netflix.com", "assets.nflxext.com", "api.telegram.org"}
var procs = []string{"firefox", "chrome", "code", "claude", "steam", "telegram-desktop", "discord", "go", "yay", "node", "spotify", "hx-pxyd"}

// where connections enter Mihomo (CLIENT_API §3.4 inbound*), weighted by repetition: TUN, the mixed port
// (system proxy) as HTTP or SOCKS5, and the shared inbound
var inbounds = []struct {
	name, typ string
	port      int
}{
	{"DEFAULT-TUN", "Tun", 0}, {"DEFAULT-TUN", "Tun", 0}, {"DEFAULT-TUN", "Tun", 0}, {"DEFAULT-TUN", "Tun", 0},
	{"DEFAULT-MIXED", "HTTP", 7897}, {"DEFAULT-MIXED", "HTTP", 7897}, {"DEFAULT-MIXED", "Socks5", 7897},
	{"hx-shared-inbound", "Socks5", 7890},
}

// rule sets for well-known hosts, so the 规则 column shows RULE-SET openai / youtube / github ...
func ruleSetOf(host string) string {
	for _, k := range []string{"openai", "anthropic", "claude", "youtube", "ytimg", "github", "telegram", "spotify", "twitter", "twimg", "steam"} {
		if strings.Contains(host, k) {
			switch k {
			case "ytimg":
				return "youtube"
			case "twimg":
				return "twitter"
			case "claude":
				return "anthropic"
			}
			return k
		}
	}
	return ""
}

func (s *server) newConn() *conn {
	s.connSeq++
	h := hosts[mrand.Intn(len(hosts))]
	g := s.groups[mrand.Intn(4)]
	rule, payload := "DOMAIN-SUFFIX", h[strings.Index(h, ".")+1:]
	if set := ruleSetOf(h); set != "" {
		rule, payload = "RULE-SET", set
	}
	if mrand.Intn(5) == 0 {
		rule, payload = "MATCH", ""
	}
	chains := []string{g.Now, g.Name}
	switch r := mrand.Intn(20); {
	case r < 7: // bilibili, CN CIDR, … straight out
		chains, rule, payload = []string{"DIRECT"}, "GEOIP", "CN"
	case r == 7:
		chains, rule, payload = []string{"REJECT"}, "RULE-SET", "reject"
	}
	in := inbounds[mrand.Intn(len(inbounds))]
	return &conn{ID: fmt.Sprintf("c%06d-%04x", s.connSeq, mrand.Intn(65535)), Host: h,
		Inbound: in.name, InboundType: in.typ, InboundPort: in.port,
		Destination: fmt.Sprintf("%d.%d.%d.%d:443", 20+mrand.Intn(200), mrand.Intn(255), mrand.Intn(255), 1+mrand.Intn(254)),
		Network:     []string{"tcp", "tcp", "tcp", "udp"}[mrand.Intn(4)], Process: procs[mrand.Intn(len(procs))], Rule: rule, RulePayload: payload,
		Chains: chains, Upload: int64(mrand.Intn(200000)), Download: int64(mrand.Intn(5000000)),
		Start: time.Now().Add(-time.Duration(mrand.Intn(3600)) * time.Second).UTC().Format(time.RFC3339)}
}

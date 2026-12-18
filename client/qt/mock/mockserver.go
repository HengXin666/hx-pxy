// mockserver: hx-pxy client profile API (docs/CLIENT_API.md) in memory, for developing and screenshotting the Qt client.
// Standard library only. Run: go run ./client/qt/mock/mockserver.go [-addr 127.0.0.1:19090] [-token-file path] [-foreign-tun]
package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	mrand "math/rand"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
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
	token     string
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
}

const prefix = "/api/v1/client"

func main() {
	addr := flag.String("addr", "127.0.0.1:19090", "listen address")
	tokenFile := flag.String("token-file", "/tmp/hx-pxy-mock/client-token", "where to write the bearer token")
	foreign := flag.Bool("foreign-tun", false, "pretend a foreign TUN (Clash Verge) is present")
	nconn := flag.Int("connections", 2000, "number of fake live connections")
	flag.Parse()
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	s := &server{token: hex.EncodeToString(b), mode: "rule", sysProxy: true, enh: map[string]string{},
		nodes: map[string]*node{}, subs: map[chan [2]string]map[string]bool{}}
	if *foreign {
		s.foreign = []string{"Meta"}
	}
	_ = os.MkdirAll(filepath.Dir(*tokenFile), 0o700)
	if err := os.WriteFile(*tokenFile, []byte(s.token+"\n"), 0o600); err != nil {
		log.Fatal(err)
	}
	s.seed(*nconn)
	go s.tick()
	mux := http.NewServeMux()
	s.routes(mux)
	log.Printf("mock hx-pxyd on http://%s%s, token in %s", *addr, prefix, *tokenFile)
	log.Fatal(http.ListenAndServe(*addr, s.auth(mux)))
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
		{Name: "CF-Tunnel", Type: "fallback", Now: cf[0], All: cf},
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
	"open.spotify.com", "twitter.com", "pbs.twimg.com", "chat.openai.com", "workbuddy.example.cn", "dns.google", "cdn.jsdelivr.net"}
var procs = []string{"firefox", "chrome", "code", "claude", "steam", "telegram-desktop", "discord", "go", "yay", "node", "spotify", "hx-pxyd"}

func (s *server) newConn() *conn {
	s.connSeq++
	h := hosts[mrand.Intn(len(hosts))]
	g := s.groups[mrand.Intn(4)]
	rule, payload := "DOMAIN-SUFFIX", h[strings.Index(h, ".")+1:]
	if mrand.Intn(5) == 0 {
		rule, payload = "MATCH", ""
	}
	return &conn{ID: fmt.Sprintf("c%06d-%04x", s.connSeq, mrand.Intn(65535)), Host: h,
		Destination: fmt.Sprintf("%d.%d.%d.%d:443", 20+mrand.Intn(200), mrand.Intn(255), mrand.Intn(255), 1+mrand.Intn(254)),
		Network:     []string{"tcp", "tcp", "tcp", "udp"}[mrand.Intn(4)], Process: procs[mrand.Intn(len(procs))], Rule: rule, RulePayload: payload,
		Chains: []string{g.Now, g.Name}, Upload: int64(mrand.Intn(200000)), Download: int64(mrand.Intn(5000000)),
		Start: time.Now().Add(-time.Duration(mrand.Intn(3600)) * time.Second).UTC().Format(time.RFC3339)}
}

func (s *server) seedRules() {
	add := func(t, p, proxy, src string) {
		s.rules = append(s.rules, obj{"type": t, "payload": p, "proxy": proxy, "source": src})
	}
	add("PROCESS-NAME", "hx-pxyd", "DIRECT", "client")
	add("DOMAIN-SUFFIX", "anthropic.com", "CLAUDE", "global:merge")
	add("DOMAIN-SUFFIX", "claude.ai", "CLAUDE", "global:merge")
	add("DOMAIN-SUFFIX", "bilibili.com", "DIRECT", "enhancement:rules")
	for i, h := range hosts {
		add([]string{"DOMAIN-SUFFIX", "DOMAIN", "DOMAIN-KEYWORD"}[i%3], h, []string{"良心云", "自动选择", "DIRECT", "WorkBuddy"}[i%4], "profile")
	}
	for i := 0; i < 260; i++ {
		add("IP-CIDR", fmt.Sprintf("%d.%d.0.0/16", 1+i%223, i%255), []string{"DIRECT", "良心云"}[i%2], "profile")
	}
	add("GEOIP", "CN", "DIRECT", "profile")
	add("MATCH", "", "漏网之鱼", "profile")
}

// ---- events ----

func (s *server) publish(event string, data any) {
	b, _ := json.Marshal(data)
	topic := event
	if event == "log" {
		topic = "logs"
	}
	for ch, topics := range s.subs {
		if topics[topic] {
			select {
			case ch <- [2]string{event, string(b)}:
			default: // slow subscriber: drop, like a bounded queue
			}
		}
	}
}

func (s *server) bump() { s.revision++; s.publish("state", s.status()) }

func (s *server) tick() {
	t := time.NewTicker(time.Second)
	logT := time.NewTicker(350 * time.Millisecond)
	for {
		select {
		case <-logT.C:
			s.mu.Lock()
			s.publish("log", s.fakeLog())
			s.mu.Unlock()
		case <-t.C:
			s.mu.Lock()
			var up, down int64
			kept := s.conns[:0]
			for _, c := range s.conns {
				if mrand.Intn(100) < 3 {
					continue
				}
				if mrand.Intn(3) == 0 {
					c.UpSpeed = int64(mrand.ExpFloat64() * 2000)
					c.DownSpeed = int64(mrand.ExpFloat64() * 9000)
				} else {
					c.UpSpeed, c.DownSpeed = c.UpSpeed/2, c.DownSpeed/2
				}
				c.Upload += c.UpSpeed
				c.Download += c.DownSpeed
				up, down = up+c.UpSpeed, down+c.DownSpeed
				kept = append(kept, c)
			}
			s.conns = kept
			for missing := s.target - len(s.conns); missing > 0; missing-- {
				s.conns = append(s.conns, s.newConn())
			}
			s.upTotal, s.downTotal = s.upTotal+up, s.downTotal+down
			s.publish("traffic", obj{"up": up, "down": down})
			s.publish("connections", s.connections())
			s.mu.Unlock()
		}
	}
}

func (s *server) fakeLog() obj {
	lv := []string{"info", "info", "info", "debug", "warning", "error"}[mrand.Intn(6)]
	c := s.conns[mrand.Intn(len(s.conns))]
	msg := fmt.Sprintf("[TCP] 127.0.0.1:%d(%s) --> %s match %s(%s) using %s", 30000+mrand.Intn(30000), c.Process, c.Host, c.Rule, c.RulePayload, strings.Join(c.Chains, "/"))
	src := "dataplane"
	switch lv {
	case "warning":
		msg = fmt.Sprintf("[TCP] dial %s (match %s) error: i/o timeout", c.Host, c.Rule)
	case "error":
		msg, src = "profile WorkBuddy: 刷新失败: 502 Bad Gateway, 保留上一份", "control"
	}
	return obj{"time": time.Now().UTC().Format(time.RFC3339Nano), "level": lv, "source": src, "message": msg}
}

// ---- views ----

func (s *server) status() obj {
	reason := ""
	if len(s.foreign) > 0 {
		reason = "foreign_tun"
	}
	foreign := s.foreign
	if foreign == nil {
		foreign = []string{}
	}
	return obj{"revision": s.revision, "mode": s.mode,
		"tun":           obj{"enabled": s.tun, "available": reason == "", "reason": reason},
		"systemProxy":   obj{"enabled": s.sysProxy, "desktop": "kde", "bypass": []string{"localhost", "127.0.0.0/8", "::1"}},
		"ports":         obj{"mixed": 7897, "socks": 0, "http": 0, "sharedInbound": 7890, "entry": 7880},
		"activeProfile": s.active, "dataplane": obj{"running": true, "version": "v1.19.29", "lastApplyError": ""}, "foreignTun": foreign}
}

func (s *server) groupView(g *group) obj {
	all := make([]*node, 0, len(g.All))
	for _, n := range g.All {
		if nd, ok := s.nodes[n]; ok {
			all = append(all, nd)
		} else { // a group used as a member
			d := s.resolve(n)
			all = append(all, &node{Name: n, Type: "group", UDP: true, Delay: d.Delay, Alive: d.Alive})
		}
	}
	return obj{"name": g.Name, "type": g.Type, "now": g.Now, "hidden": g.Hidden, "icon": g.Icon, "all": all}
}

func (s *server) groupsView() []obj {
	out := make([]obj, 0, len(s.groups))
	for _, g := range s.groups {
		out = append(out, s.groupView(g))
	}
	return out
}

// resolve follows a group's selection down to a real node.
func (s *server) resolve(name string) *node {
	for i := 0; i < 8; i++ {
		if n, ok := s.nodes[name]; ok {
			return n
		}
		g := s.find(name)
		if g == nil {
			break
		}
		name = g.Now
	}
	return &node{}
}

func (s *server) find(name string) *group {
	for _, g := range s.groups {
		if g.Name == name {
			return g
		}
	}
	return nil
}

func (s *server) connections() obj {
	return obj{"uploadTotal": s.upTotal, "downloadTotal": s.downTotal, "items": s.conns}
}

func (s *server) profilesView() obj { return obj{"active": s.active, "items": s.profiles} }

func (s *server) profileByID(id string) *profile {
	for _, p := range s.profiles {
		if p.ID == id {
			return p
		}
	}
	return nil
}

// ---- http ----

func (s *server) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+s.token {
			writeErr(w, 401, "unauthorized", "缺少或错误的本机令牌")
			return
		}
		s.mu.Lock()
		w.Header().Set("X-HX-Revision", strconv.FormatUint(s.revision, 10))
		s.mu.Unlock()
		next.ServeHTTP(w, r)
	})
}

func writeErr(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(obj{"error": obj{"code": code, "message": msg}})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// write locks the state, checks If-Match, runs fn; fn returns the response body or an error triple.
func (s *server) write(fn func(w http.ResponseWriter, r *http.Request, body obj) (any, bool)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		body := obj{}
		if strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") && len(raw) > 0 {
			if json.Unmarshal(raw, &body) != nil {
				writeErr(w, 400, "bad_request", "请求体不是 JSON")
				return
			}
		}
		body["_raw"] = string(raw)
		s.mu.Lock()
		defer s.mu.Unlock()
		if im := r.Header.Get("If-Match"); im != "" && im != strconv.FormatUint(s.revision, 10) {
			writeErr(w, 409, "revision_conflict", "状态已被另一个前端修改")
			return
		}
		out, changed := fn(w, r, body)
		if out == nil {
			return // fn wrote an error
		}
		if changed {
			s.bump()
			if out, ok := out.(obj); ok && out["revision"] != nil {
				out["revision"] = s.revision
			}
		}
		w.Header().Set("X-HX-Revision", strconv.FormatUint(s.revision, 10))
		if str, ok := out.(string); ok {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = io.WriteString(w, str)
			return
		}
		writeJSON(w, out)
	}
}

func (s *server) read(fn func(r *http.Request) any) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		out := fn(r)
		s.mu.Unlock()
		if str, ok := out.(string); ok {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = io.WriteString(w, str)
			return
		}
		if out == nil {
			writeErr(w, 404, "not_found", "没有这个资源")
			return
		}
		writeJSON(w, out)
	}
}

func (s *server) routes(m *http.ServeMux) {
	m.HandleFunc("GET "+prefix+"/status", s.read(func(*http.Request) any { return s.status() }))
	m.HandleFunc("PUT "+prefix+"/mode", s.write(func(w http.ResponseWriter, _ *http.Request, b obj) (any, bool) {
		mode, _ := b["mode"].(string)
		if mode != "rule" && mode != "global" && mode != "direct" {
			writeErr(w, 400, "bad_mode", "mode 只能是 rule / global / direct")
			return nil, false
		}
		s.mode = mode
		return s.status(), true
	}))
	m.HandleFunc("PUT "+prefix+"/tun", s.write(func(w http.ResponseWriter, _ *http.Request, b obj) (any, bool) {
		on, _ := b["enabled"].(bool)
		if on && len(s.foreign) > 0 {
			writeErr(w, 409, "tun_unavailable", "发现外来 TUN: "+strings.Join(s.foreign, ", "))
			return nil, false
		}
		s.tun = on
		return s.status(), true
	}))
	m.HandleFunc("PUT "+prefix+"/system-proxy", s.write(func(_ http.ResponseWriter, _ *http.Request, b obj) (any, bool) {
		s.sysProxy, _ = b["enabled"].(bool)
		return s.status(), true
	}))
	s.profileRoutes(m)
	s.groupRoutes(m)
	m.HandleFunc("GET "+prefix+"/connections", s.read(func(*http.Request) any { return s.connections() }))
	m.HandleFunc("DELETE "+prefix+"/connections/{id}", s.write(func(w http.ResponseWriter, r *http.Request, _ obj) (any, bool) {
		id := r.PathValue("id")
		for i, c := range s.conns {
			if c.ID == id {
				s.conns = append(s.conns[:i], s.conns[i+1:]...)
				return obj{}, false
			}
		}
		writeErr(w, 404, "not_found", "连接不存在")
		return nil, false
	}))
	m.HandleFunc("DELETE "+prefix+"/connections", s.write(func(http.ResponseWriter, *http.Request, obj) (any, bool) {
		s.conns = s.conns[:0]
		return obj{}, false
	}))
	m.HandleFunc("GET "+prefix+"/rules", s.read(func(*http.Request) any { return s.rules }))
	m.HandleFunc("GET "+prefix+"/events", s.events)
}

func (s *server) profileRoutes(m *http.ServeMux) {
	m.HandleFunc("GET "+prefix+"/profiles", s.read(func(*http.Request) any { return s.profilesView() }))
	m.HandleFunc("POST "+prefix+"/profiles", s.write(func(w http.ResponseWriter, _ *http.Request, b obj) (any, bool) {
		name, _ := b["name"].(string)
		typ, _ := b["type"].(string)
		if name == "" || (typ != "remote" && typ != "local") {
			writeErr(w, 400, "bad_request", "需要 name 与 type (remote / local)")
			return nil, false
		}
		p := &profile{ID: fmt.Sprintf("p_%d", s.nextID), Name: name, Type: typ, UpdatedAt: time.Now().UTC().Format(time.RFC3339)}
		s.nextID++
		if typ == "remote" {
			u, _ := b["url"].(string)
			if len(u) > 24 {
				u = u[:24] + "…"
			}
			p.URLMasked = u
			if v, ok := b["autoUpdateMinutes"].(float64); ok {
				p.AutoUpdateMinutes = int(v)
			}
		} else {
			p.content, _ = b["content"].(string)
		}
		s.profiles = append(s.profiles, p)
		return p, true
	}))
	m.HandleFunc("PUT "+prefix+"/profiles/active", s.write(func(w http.ResponseWriter, _ *http.Request, b obj) (any, bool) {
		id, _ := b["id"].(string)
		p := s.profileByID(id)
		if p == nil {
			writeErr(w, 404, "not_found", "没有这个配置")
			return nil, false
		}
		if strings.Contains(p.content, "INVALID") {
			writeErr(w, 422, "compile_failed", "编译失败: 配置含 INVALID, 已回滚")
			return nil, false
		}
		s.active = id
		return s.status(), true
	}))
	m.HandleFunc("PUT "+prefix+"/profiles/{id}", s.write(func(w http.ResponseWriter, r *http.Request, b obj) (any, bool) {
		p := s.profileByID(r.PathValue("id"))
		if p == nil {
			writeErr(w, 404, "not_found", "没有这个配置")
			return nil, false
		}
		if v, ok := b["name"].(string); ok && v != "" {
			p.Name = v
		}
		if v, ok := b["autoUpdateMinutes"].(float64); ok {
			p.AutoUpdateMinutes = int(v)
		}
		return p, true
	}))
	m.HandleFunc("DELETE "+prefix+"/profiles/{id}", s.write(func(w http.ResponseWriter, r *http.Request, _ obj) (any, bool) {
		id := r.PathValue("id")
		if id == s.active {
			writeErr(w, 409, "profile_active", "不能删除正在使用的配置")
			return nil, false
		}
		for i, p := range s.profiles {
			if p.ID == id {
				s.profiles = append(s.profiles[:i], s.profiles[i+1:]...)
				return obj{}, true
			}
		}
		writeErr(w, 404, "not_found", "没有这个配置")
		return nil, false
	}))
	m.HandleFunc("POST "+prefix+"/profiles/{id}/refresh", s.write(func(w http.ResponseWriter, r *http.Request, _ obj) (any, bool) {
		p := s.profileByID(r.PathValue("id"))
		if p == nil {
			writeErr(w, 404, "not_found", "没有这个配置")
			return nil, false
		}
		if p.Type == "remote" && p.ID != "p_2" {
			p.UpdatedAt, p.LastError = time.Now().UTC().Format(time.RFC3339), ""
		}
		return p, true
	}))
	m.HandleFunc("GET "+prefix+"/profiles/{id}/content", s.read(func(r *http.Request) any {
		if p := s.profileByID(r.PathValue("id")); p != nil {
			return p.content
		}
		return nil
	}))
	m.HandleFunc("GET "+prefix+"/enhancements/{scope}/{kind}", s.read(func(r *http.Request) any {
		return s.enh[r.PathValue("scope")+"/"+r.PathValue("kind")]
	}))
	m.HandleFunc("PUT "+prefix+"/enhancements/{scope}/{kind}", s.write(func(w http.ResponseWriter, r *http.Request, b obj) (any, bool) {
		text, _ := b["_raw"].(string)
		if i := strings.Index(text, "INVALID"); i >= 0 {
			line := strings.Count(text[:i], "\n") + 1
			writeErr(w, 422, "compile_failed", fmt.Sprintf("第 %d 行: 未知字段 INVALID (%s 增强编译失败, 未保存)", line, r.PathValue("kind")))
			return nil, false
		}
		s.enh[r.PathValue("scope")+"/"+r.PathValue("kind")] = text
		return obj{}, true
	}))
	m.HandleFunc("POST "+prefix+"/import/verge", s.write(func(http.ResponseWriter, *http.Request, obj) (any, bool) {
		if !s.imported {
			s.imported = true
			s.profiles = append(s.profiles, &profile{ID: fmt.Sprintf("p_%d", s.nextID), Name: "Verge · 机场A", Type: "remote",
				URLMasked: "https://airport-a.example/…", UpdatedAt: time.Now().UTC().Format(time.RFC3339), AutoUpdateMinutes: 1440})
			s.nextID++
		}
		return obj{"profiles": 2, "enhancements": 11, "active": s.active, "skipped": []string{"script 增强 R7xYz: 引用了 Verge 专有 API, 已跳过"}}, true
	}))
}

func (s *server) groupRoutes(m *http.ServeMux) {
	m.HandleFunc("GET "+prefix+"/groups", s.read(func(*http.Request) any { return s.groupsView() }))
	m.HandleFunc("PUT "+prefix+"/groups/{name}", s.write(func(w http.ResponseWriter, r *http.Request, b obj) (any, bool) {
		g := s.find(r.PathValue("name"))
		now, _ := b["now"].(string)
		if g == nil || g.Type != "select" {
			writeErr(w, 404, "not_found", "没有这个可选择的代理组")
			return nil, false
		}
		for _, n := range g.All {
			if n == now {
				g.Now = now
				s.publish("groups", s.groupsView())
				return s.groupView(g), true
			}
		}
		writeErr(w, 400, "bad_node", "组里没有这个节点")
		return nil, false
	}))
	delay := func(n *node) {
		if mrand.Intn(12) == 0 {
			n.Delay, n.Alive = 0, false
		} else {
			n.Delay, n.Alive = 40+int(mrand.ExpFloat64()*180), true
		}
	}
	m.HandleFunc("POST "+prefix+"/groups/{name}/delay", func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(700 * time.Millisecond)
		s.write(func(w http.ResponseWriter, r *http.Request, _ obj) (any, bool) {
			g := s.find(r.PathValue("name"))
			if g == nil {
				writeErr(w, 404, "not_found", "没有这个代理组")
				return nil, false
			}
			out := obj{}
			for _, name := range g.All {
				if n, ok := s.nodes[name]; ok && n.Type != "direct" && n.Type != "reject" {
					delay(n)
					out[name] = n.Delay
				}
			}
			s.publish("groups", s.groupsView())
			return out, false
		})(w, r)
	})
	m.HandleFunc("POST "+prefix+"/proxies/{name}/delay", s.write(func(w http.ResponseWriter, r *http.Request, _ obj) (any, bool) {
		n, ok := s.nodes[r.PathValue("name")]
		if !ok {
			writeErr(w, 404, "not_found", "没有这个节点")
			return nil, false
		}
		delay(n)
		s.publish("groups", s.groupsView())
		return obj{"delay": n.Delay}, false
	}))
}

func (s *server) events(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, 500, "no_flush", "streaming unsupported")
		return
	}
	topics := map[string]bool{}
	q := r.URL.Query().Get("topics")
	if q == "" {
		q = "state,traffic"
	}
	for _, t := range strings.Split(q, ",") {
		topics[strings.TrimSpace(t)] = true
	}
	ch := make(chan [2]string, 64)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	s.mu.Lock()
	s.subs[ch] = topics
	first, _ := json.Marshal(s.status())
	s.mu.Unlock()
	defer func() { s.mu.Lock(); delete(s.subs, ch); s.mu.Unlock() }()
	if topics["state"] {
		fmt.Fprintf(w, "event: state\ndata: %s\n\n", first)
	}
	fl.Flush()
	hb := time.NewTicker(15 * time.Second)
	defer hb.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-hb.C:
			fmt.Fprint(w, ": ping\n\n")
		case ev := <-ch:
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev[0], ev[1])
		}
		fl.Flush()
	}
}

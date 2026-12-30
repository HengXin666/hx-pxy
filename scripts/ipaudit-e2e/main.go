// Command ipaudit-e2e serves a fake internet behind many fake exits and
// writes a Clash profile whose nodes use them, so the automatic IP audit can
// be run end to end with a real Mihomo and no network. See README.md
package main

import (
	"crypto/tls"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
)

/*
自动 IP 质量分类: 假出口与假互联网, 用真 Mihomo 跑七千节点
.agents/notes/implemented/feature/2026-12-30-ip-auto-class.md
*/
func main() {
	nodes := flag.Int("nodes", 7000, "nodes in the profile")
	exits := flag.Int("exits", 350, "distinct exits the nodes share")
	dead := flag.Int("dead", 50, "every n-th node points at a closed port (0: none)")
	basePort := flag.Int("base-port", 30000, "first exit port")
	recording := flag.String("recording", "internal/ipaudit/testdata/aws-oregon", "recorded answers")
	out := flag.String("out", "ipaudit-e2e", "directory for profile.yaml, ca.pem and info.json")
	flag.Parse()
	if err := os.MkdirAll(*out, 0o755); err != nil {
		log.Fatal(err)
	}
	recorded, err := loadRecording(*recording)
	if err != nil {
		log.Fatal(err)
	}
	ca, err := newAuthority(filepath.Join(*out, "ca.pem"))
	if err != nil {
		log.Fatal(err)
	}
	internet := &fakeNet{recorded: recorded, hits: map[string]int{}}
	tlsListener, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{GetCertificate: ca.certificate})
	if err != nil {
		log.Fatal(err)
	}
	httpListener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		log.Fatal(err)
	}
	go func() { _ = http.Serve(tlsListener, internet) }()
	go func() { _ = http.Serve(httpListener, internet) }()
	for index := range *exits {
		listener, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", *basePort+index))
		if err != nil {
			log.Fatal(err)
		}
		source := net.IPv4(127, 1, byte(index>>8), byte(index))
		go exit{index: index, source: source, tlsAddr: tlsListener.Addr().String(), httpAddr: httpListener.Addr().String()}.serve(listener)
	}
	closed := *basePort + *exits + 100
	if err := os.WriteFile(filepath.Join(*out, "profile.yaml"), []byte(profileYAML(*nodes, *exits, *dead, *basePort, closed)), 0o644); err != nil {
		log.Fatal(err)
	}
	info, _ := json.MarshalIndent(map[string]any{"nodes": *nodes, "exits": *exits, "dead": *dead, "tls": tlsListener.Addr().String()}, "", " ")
	_ = os.WriteFile(filepath.Join(*out, "info.json"), info, 0o644)
	log.Printf("serving %d exits for %d nodes; profile in %s", *exits, *nodes, *out)
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM, syscall.SIGUSR1)
	for received := range signals {
		internet.mu.Lock()
		hits, _ := json.Marshal(internet.hits)
		internet.mu.Unlock()
		_ = os.WriteFile(filepath.Join(*out, "hits.json"), hits, 0o644)
		if received != syscall.SIGUSR1 {
			return
		}
	}
}

var regions = []string{"香港", "台湾", "日本", "新加坡", "美国", "韩国", "英国", "德国"}

// profileYAML: node i uses exit i % exits; every dead-th node is dead
func profileYAML(nodes, exits, dead, basePort, closed int) string {
	var out strings.Builder
	out.WriteString("mixed-port: 7890\nmode: rule\nproxies:\n")
	names := make([]string, nodes)
	for i := range nodes {
		names[i] = fmt.Sprintf("%s %04d | 专线", regions[i%len(regions)], i)
		port := basePort + i%exits
		if dead > 0 && i%dead == dead-1 {
			port = closed
		}
		fmt.Fprintf(&out, "  - {name: '%s', type: socks5, server: 127.0.0.1, port: %d, udp: false}\n", names[i], port)
	}
	out.WriteString("proxy-groups:\n  - name: 节点选择\n    type: select\n    proxies:\n")
	for _, name := range names {
		fmt.Fprintf(&out, "      - '%s'\n", name)
	}
	out.WriteString("rules:\n  - MATCH,节点选择\n")
	return out.String()
}

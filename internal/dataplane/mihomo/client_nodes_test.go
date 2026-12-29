package mihomo

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestClientNodeConverterReadsEveryNodeListShape(t *testing.T) {
	vmess := "vmess://" + base64.StdEncoding.EncodeToString([]byte(
		`{"v":"2","ps":"jp","add":"203.0.113.3","port":"443","id":"0b0e1d7c-5d2a-4b8e-9c1e-2f5a3c4d6e7f","aid":"0","net":"ws","path":"/w","tls":"tls","host":"a.example"}`))
	uris := strings.Join([]string{
		"ss://" + base64.RawURLEncoding.EncodeToString([]byte("aes-128-gcm:pw")) + "@203.0.113.1:8388#hk",
		"trojan://pw@203.0.113.2:443?sni=t.example#us",
		vmess,
		"nonsense://x",
	}, "\n")
	singBox := `{"outbounds":[{"type":"shadowsocks","tag":"sg","server":"203.0.113.4","server_port":8388,"method":"aes-128-gcm","password":"pw"},{"type":"direct","tag":"direct"}]}`

	cases := []struct {
		name, content, format string
		types                 []string
		skipped               int
	}{
		{"uri list", uris, "uri-list", []string{"ss", "trojan", "vmess"}, 1},
		{"base64 v2ray", base64.StdEncoding.EncodeToString([]byte(uris)), "base64-uri-list", []string{"ss", "trojan", "vmess"}, 1},
		{"sing-box", singBox, "sing-box-json", []string{"ss"}, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			converted, err := ClientNodeConverter{}.ConvertNodes([]byte(c.content))
			if err != nil {
				t.Fatal(err)
			}
			if converted.Format != c.format || converted.Skipped != c.skipped {
				t.Fatalf("format %q skipped %d, want %q %d", converted.Format, converted.Skipped, c.format, c.skipped)
			}
			if len(converted.Proxies) != len(c.types) {
				t.Fatalf("proxies = %v", converted.Proxies)
			}
			for index, proxy := range converted.Proxies {
				if proxy["type"] != c.types[index] || proxy["name"] == "" || proxy["server"] == nil {
					t.Fatalf("proxy %d = %v", index, proxy)
				}
			}
			if c.name != "sing-box" {
				vm := converted.Proxies[2]
				if vm["uuid"] == nil || vm["network"] != "ws" || vm["tls"] != true {
					t.Fatalf("vmess fields = %v", vm)
				}
			}
		})
	}
	if _, err := (ClientNodeConverter{}).ConvertNodes([]byte("<html>login</html>")); err == nil {
		t.Fatal("an HTML page is not a node list")
	}
}

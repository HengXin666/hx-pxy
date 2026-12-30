package sysproxy

import (
	"net"
	"net/url"
	"strconv"
	"strings"
)

// GNOME keys the loopback check reads.
const (
	gnomeModeKey = "org.gnome.system.proxy mode"
)

var gnomeHostPortKeys = [][2]string{
	{"org.gnome.system.proxy.http host", "org.gnome.system.proxy.http port"},
	{"org.gnome.system.proxy.https host", "org.gnome.system.proxy.https port"},
	{"org.gnome.system.proxy.socks host", "org.gnome.system.proxy.socks port"},
}

/*
系统代理恢复记录不得记下指向本机的别家代理 (#51 R17)
.agents/notes/implemented/bug-fix/2026-12-20-sysproxy-restore-skips-local-proxy.md
*/
func dropLocalKDE(values map[string]string) (string, int, bool) {
	if values["ProxyType"] != "1" {
		return "", 0, false
	}
	for _, key := range []string{"httpProxy", "httpsProxy", "socksProxy"} {
		host, port, ok := parseKDEProxy(values[key])
		if ok && isLoopbackHost(host) {
			values["ProxyType"] = "0"
			for _, clear := range []string{"httpProxy", "httpsProxy", "socksProxy"} {
				values[clear] = ""
			}
			return host, port, true
		}
	}
	return "", 0, false
}

func dropLocalGNOME(values map[string]string) (string, int, bool) {
	if values[gnomeModeKey] != "'manual'" {
		return "", 0, false
	}
	for _, pair := range gnomeHostPortKeys {
		host := gvariantText(values[pair[0]])
		port, _ := strconv.Atoi(gvariantText(values[pair[1]]))
		if host != "" && isLoopbackHost(host) {
			values[gnomeModeKey] = "'none'"
			for _, clear := range gnomeHostPortKeys {
				values[clear[0]] = "''"
				values[clear[1]] = "0"
			}
			return host, port, true
		}
	}
	return "", 0, false
}

func describeLocal(host string, port, ownPort int) string {
	owner := "foreign"
	if port == ownPort {
		owner = "stale hx-pxy"
	}
	return owner + " " + net.JoinHostPort(host, strconv.Itoa(port))
}

// parseKDEProxy reads "http://127.0.0.1 7897" (KDE's space form) or
// "http://127.0.0.1:7897".
func parseKDEProxy(value string) (string, int, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", 0, false
	}
	if before, after, found := strings.Cut(value, " "); found {
		port, err := strconv.Atoi(strings.TrimSpace(after))
		if err != nil {
			return "", 0, false
		}
		value = before
		if !strings.Contains(value, "://") {
			value = "http://" + value
		}
		parsed, err := url.Parse(value)
		if err != nil {
			return "", 0, false
		}
		return parsed.Hostname(), port, true
	}
	if !strings.Contains(value, "://") {
		value = "http://" + value
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.Hostname() == "" {
		return "", 0, false
	}
	port, _ := strconv.Atoi(parsed.Port())
	return parsed.Hostname(), port, true
}

func isLoopbackHost(host string) bool {
	host = strings.Trim(strings.TrimSpace(host), "[]")
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

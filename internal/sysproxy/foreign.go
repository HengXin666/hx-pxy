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
func dropLocalProxy(record *restoreRecord, ownPort int) (dropped string) {
	switch record.Desktop {
	case DesktopKDE:
		if record.KDE["ProxyType"] != "1" {
			return ""
		}
		for _, key := range []string{"httpProxy", "httpsProxy", "socksProxy"} {
			host, port, ok := parseKDEProxy(record.KDE[key])
			if ok && isLoopbackHost(host) {
				record.KDE["ProxyType"] = "0"
				for _, clear := range []string{"httpProxy", "httpsProxy", "socksProxy"} {
					record.KDE[clear] = ""
				}
				return describeLocal(host, port, ownPort)
			}
		}
	case DesktopGNOME:
		if record.GNOME[gnomeModeKey] != "'manual'" {
			return ""
		}
		for _, pair := range gnomeHostPortKeys {
			host := strings.Trim(record.GNOME[pair[0]], "'")
			port, _ := strconv.Atoi(record.GNOME[pair[1]])
			if host != "" && isLoopbackHost(host) {
				record.GNOME[gnomeModeKey] = "'none'"
				for _, clear := range gnomeHostPortKeys {
					record.GNOME[clear[0]] = "''"
					record.GNOME[clear[1]] = "0"
				}
				return describeLocal(host, port, ownPort)
			}
		}
	}
	return ""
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

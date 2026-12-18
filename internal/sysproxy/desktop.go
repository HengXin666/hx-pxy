package sysproxy

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// KDE keeps the proxy in kioslaverc [Proxy Settings]; ProxyType 1 is manual.
const kdeGroup = "Proxy Settings"

var kdeKeys = []string{"ProxyType", "httpProxy", "httpsProxy", "socksProxy", "NoProxyFor"}

func kdeProxyValues(host string, port int, bypass []string) map[string]string {
	// KDE separates host and port with a space.
	address := host + " " + strconv.Itoa(port)
	return map[string]string{
		"ProxyType":  "1",
		"httpProxy":  "http://" + address,
		"httpsProxy": "http://" + address,
		"socksProxy": "socks://" + address,
		"NoProxyFor": strings.Join(bypass, ","),
	}
}

func (s *Service) readKDE(ctx context.Context) (map[string]string, error) {
	values := make(map[string]string, len(kdeKeys))
	for _, key := range kdeKeys {
		value, err := s.config.Runner.Run(ctx, "kreadconfig6", "--file", "kioslaverc", "--group", kdeGroup, "--key", key)
		if err != nil {
			return nil, fmt.Errorf("read KDE proxy setting %s: %w", key, err)
		}
		values[key] = value
	}
	return values, nil
}

// writeKDE writes the keys in a fixed order (an empty value deletes the key,
// which is how a never-set key is restored) and tells KIO to reload.
func (s *Service) writeKDE(ctx context.Context, values map[string]string) error {
	for _, key := range kdeKeys {
		value, present := values[key]
		if !present {
			continue
		}
		args := []string{"--file", "kioslaverc", "--group", kdeGroup, "--key", key}
		if value == "" {
			args = append(args, "--delete")
		} else {
			args = append(args, value)
		}
		if _, err := s.config.Runner.Run(ctx, "kwriteconfig6", args...); err != nil {
			return fmt.Errorf("write KDE proxy setting %s: %w", key, err)
		}
	}
	if _, err := s.config.Runner.Run(ctx, "dbus-send", "--type=signal", "/KIO/Scheduler",
		"org.kde.KIO.Scheduler.reparseSlaveConfiguration", "string:"); err != nil {
		return fmt.Errorf("notify KIO of proxy change: %w", err)
	}
	return nil
}

// GNOME keys are "schema key"; values are GVariant text, which gsettings
// both prints and accepts, so a captured value restores verbatim.
var gnomeKeys = []string{
	"org.gnome.system.proxy mode",
	"org.gnome.system.proxy ignore-hosts",
	"org.gnome.system.proxy.http host", "org.gnome.system.proxy.http port",
	"org.gnome.system.proxy.https host", "org.gnome.system.proxy.https port",
	"org.gnome.system.proxy.socks host", "org.gnome.system.proxy.socks port",
}

func gnomeProxyValues(host string, port int, bypass []string) map[string]string {
	quoted := make([]string, 0, len(bypass))
	for _, entry := range bypass {
		quoted = append(quoted, "'"+strings.ReplaceAll(entry, "'", "")+"'")
	}
	portText := strconv.Itoa(port)
	return map[string]string{
		"org.gnome.system.proxy mode":         "'manual'",
		"org.gnome.system.proxy ignore-hosts": "[" + strings.Join(quoted, ", ") + "]",
		"org.gnome.system.proxy.http host":    "'" + host + "'", "org.gnome.system.proxy.http port": portText,
		"org.gnome.system.proxy.https host": "'" + host + "'", "org.gnome.system.proxy.https port": portText,
		"org.gnome.system.proxy.socks host": "'" + host + "'", "org.gnome.system.proxy.socks port": portText,
	}
}

func (s *Service) readGNOME(ctx context.Context) (map[string]string, error) {
	values := make(map[string]string, len(gnomeKeys))
	for _, key := range gnomeKeys {
		schema, name, _ := strings.Cut(key, " ")
		value, err := s.config.Runner.Run(ctx, "gsettings", "get", schema, name)
		if err != nil {
			return nil, fmt.Errorf("read GNOME proxy setting %s: %w", key, err)
		}
		values[key] = value
	}
	return values, nil
}

// writeGNOME writes mode last, so the switch flips only once every other
// key holds its final value.
func (s *Service) writeGNOME(ctx context.Context, values map[string]string) error {
	keys := make([]string, 0, len(values))
	for key := range values {
		if key != "org.gnome.system.proxy mode" {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	if _, present := values["org.gnome.system.proxy mode"]; present {
		keys = append(keys, "org.gnome.system.proxy mode")
	}
	for _, key := range keys {
		schema, name, _ := strings.Cut(key, " ")
		if _, err := s.config.Runner.Run(ctx, "gsettings", "set", schema, name, values[key]); err != nil {
			return fmt.Errorf("write GNOME proxy setting %s: %w", key, err)
		}
	}
	return nil
}

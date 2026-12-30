package sysproxy

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"strconv"
	"strings"
)

// KDE keeps the proxy in kioslaverc [Proxy Settings]; ProxyType 1 is manual.
const kdeGroup = "Proxy Settings"

var kdeKeys = []string{"ProxyType", "httpProxy", "httpsProxy", "socksProxy", "NoProxyFor"}

// kdeBackend is kioslaverc, read by KIO and every KDE application.
type kdeBackend struct {
	runner Runner
	logger *slog.Logger
}

func (kdeBackend) name() string   { return BackendKDE }
func (kdeBackend) source() string { return "kioslaverc [Proxy Settings]" }

func (b kdeBackend) present(context.Context) bool { return b.runner.Available("kwriteconfig6") }

func (kdeBackend) proxyValues(host string, port int, bypass []string) map[string]string {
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

func (b kdeBackend) read(ctx context.Context) (map[string]string, error) {
	values := make(map[string]string, len(kdeKeys))
	for _, key := range kdeKeys {
		value, err := b.runner.Run(ctx, "kreadconfig6", "--file", "kioslaverc", "--group", kdeGroup, "--key", key)
		if err != nil {
			return nil, fmt.Errorf("read KDE proxy setting %s: %w", key, err)
		}
		values[key] = value
	}
	return values, nil
}

// write writes the keys in a fixed order (an empty value deletes the key,
// which is how a never-set key is restored) and asks KIO to reload. The
// reload is best effort: the file already holds the values and every KIO
// process reads it at start, and at logout the session bus is gone before
// the daemon restores (#174: "notify KIO ... dbus-send: exit status 1").
func (b kdeBackend) write(ctx context.Context, values map[string]string) error {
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
		if _, err := b.runner.Run(ctx, "kwriteconfig6", args...); err != nil {
			return fmt.Errorf("write KDE proxy setting %s: %w", key, err)
		}
	}
	if _, err := b.runner.Run(ctx, "dbus-send", "--type=signal", "/KIO/Scheduler",
		"org.kde.KIO.Scheduler.reparseSlaveConfiguration", "string:"); err != nil {
		b.logger.Warn("KIO not told about the proxy change; running KDE applications pick it up on restart",
			"component", "sysproxy", "error", err)
	}
	return nil
}

func (b kdeBackend) value(values map[string]string) BackendValue {
	value := BackendValue{Name: BackendKDE, Source: b.source()}
	switch values["ProxyType"] {
	case "", "0":
		value.Mode = ModeNone
	case "1":
		value.Mode = ModeManual
		value.Host, value.Port, _ = parseKDEProxy(values["httpProxy"])
	case "2", "3":
		value.Mode = ModeAuto
	default:
		value.Mode = ModeOther
	}
	return value
}

func (kdeBackend) dropLocal(values map[string]string) (string, int, bool) {
	return dropLocalKDE(values)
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

// gsettingsBackend is org.gnome.system.proxy in dconf. GNOME reads it, and
// so do Firefox, Chromium and GTK applications on any desktop, KDE included.
type gsettingsBackend struct{ runner Runner }

func (gsettingsBackend) name() string   { return BackendGSettings }
func (gsettingsBackend) source() string { return "gsettings org.gnome.system.proxy" }

// present needs the tool and the schema: without gsettings-desktop-schemas
// no reader exists.
func (b gsettingsBackend) present(ctx context.Context) bool {
	if !b.runner.Available("gsettings") {
		return false
	}
	_, err := b.runner.Run(ctx, "gsettings", "writable", "org.gnome.system.proxy", "mode")
	return err == nil
}

func (gsettingsBackend) proxyValues(host string, port int, bypass []string) map[string]string {
	quoted := make([]string, 0, len(bypass))
	for _, entry := range bypass {
		quoted = append(quoted, "'"+strings.ReplaceAll(entry, "'", "")+"'")
	}
	portText := strconv.Itoa(port)
	return map[string]string{
		gnomeModeKey:                          "'manual'",
		"org.gnome.system.proxy ignore-hosts": "[" + strings.Join(quoted, ", ") + "]",
		"org.gnome.system.proxy.http host":    "'" + host + "'", "org.gnome.system.proxy.http port": portText,
		"org.gnome.system.proxy.https host": "'" + host + "'", "org.gnome.system.proxy.https port": portText,
		"org.gnome.system.proxy.socks host": "'" + host + "'", "org.gnome.system.proxy.socks port": portText,
	}
}

func (b gsettingsBackend) read(ctx context.Context) (map[string]string, error) {
	values := make(map[string]string, len(gnomeKeys))
	for _, key := range gnomeKeys {
		schema, name, _ := strings.Cut(key, " ")
		value, err := b.runner.Run(ctx, "gsettings", "get", schema, name)
		if err != nil {
			return nil, fmt.Errorf("read GNOME proxy setting %s: %w", key, err)
		}
		values[key] = value
	}
	return values, nil
}

// write writes mode last, so the switch flips only once every other key
// holds its final value, then reads mode back: without a session bus
// gsettings falls back to a memory backend and "succeeds" without writing.
func (b gsettingsBackend) write(ctx context.Context, values map[string]string) error {
	keys := make([]string, 0, len(values))
	for key := range values {
		if key != gnomeModeKey {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	mode, writeMode := values[gnomeModeKey]
	if writeMode {
		keys = append(keys, gnomeModeKey)
	}
	for _, key := range keys {
		schema, name, _ := strings.Cut(key, " ")
		if _, err := b.runner.Run(ctx, "gsettings", "set", schema, name, values[key]); err != nil {
			return fmt.Errorf("write GNOME proxy setting %s: %w", key, err)
		}
	}
	if !writeMode {
		return nil
	}
	got, err := b.runner.Run(ctx, "gsettings", "get", "org.gnome.system.proxy", "mode")
	if err != nil {
		return fmt.Errorf("read back GNOME proxy mode: %w", err)
	}
	if gvariantText(got) != gvariantText(mode) {
		return fmt.Errorf("GNOME proxy mode reads %s after writing %s (no session bus?)", got, mode)
	}
	return nil
}

func (b gsettingsBackend) value(values map[string]string) BackendValue {
	value := BackendValue{Name: BackendGSettings, Source: b.source()}
	switch gvariantText(values[gnomeModeKey]) {
	case "", "none":
		value.Mode = ModeNone
	case "manual":
		value.Mode = ModeManual
		value.Host = gvariantText(values["org.gnome.system.proxy.http host"])
		value.Port, _ = strconv.Atoi(gvariantText(values["org.gnome.system.proxy.http port"]))
	case "auto":
		value.Mode = ModeAuto
	default:
		value.Mode = ModeOther
	}
	return value
}

func (gsettingsBackend) dropLocal(values map[string]string) (string, int, bool) {
	return dropLocalGNOME(values)
}

// gvariantText strips the quotes gsettings prints around a string and the
// type prefix it prints for some integers ("uint32 7897").
func gvariantText(value string) string {
	value = strings.TrimSpace(value)
	if _, number, found := strings.Cut(value, " "); found && !strings.HasPrefix(value, "'") {
		value = number
	}
	return strings.Trim(value, "'")
}

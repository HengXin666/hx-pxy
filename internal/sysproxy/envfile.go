package sysproxy

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strconv"
	"strings"
)

// envBackend is ~/.config/environment.d/90-hx-pxy.conf, which systemd
// hands to every program of the next login session. Its values are the
// file as a whole: "existed" ("true" or "") and "contents".
type envBackend struct{ path string }

const (
	envExistedKey  = "existed"
	envContentsKey = "contents"
)

func (envBackend) name() string                 { return BackendEnv }
func (b envBackend) source() string             { return b.path }
func (envBackend) present(context.Context) bool { return true }

func (envBackend) proxyValues(host string, port int, bypass []string) map[string]string {
	return map[string]string{envExistedKey: "true", envContentsKey: environmentContents(host, port, bypass)}
}

func (b envBackend) read(context.Context) (map[string]string, error) {
	file, err := os.Open(b.path)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]string{envExistedKey: "", envContentsKey: ""}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read proxy environment file: %w", err)
	}
	defer file.Close()
	// The file is ours and small; bound the read anyway.
	contents, err := io.ReadAll(io.LimitReader(file, 64<<10))
	if err != nil {
		return nil, fmt.Errorf("read proxy environment file: %w", err)
	}
	return map[string]string{envExistedKey: "true", envContentsKey: string(contents)}, nil
}

func (b envBackend) write(_ context.Context, values map[string]string) error {
	if values[envExistedKey] == "true" {
		return writeFileAtomic(b.path, []byte(values[envContentsKey]), 0o644)
	}
	if err := os.Remove(b.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove proxy environment file: %w", err)
	}
	return nil
}

func (b envBackend) value(values map[string]string) BackendValue {
	value := BackendValue{Name: BackendEnv, Source: b.source(), Mode: ModeNone}
	proxy := environmentValue(values[envContentsKey], "http_proxy")
	if values[envExistedKey] != "true" || proxy == "" {
		return value
	}
	value.Mode = ModeManual
	if parsed, err := url.Parse(proxy); err == nil {
		value.Host = parsed.Hostname()
		value.Port, _ = strconv.Atoi(parsed.Port())
	}
	return value
}

// dropLocal forgets a file that points at a loopback proxy: the file is
// hx-pxy's own, so such a file is a stale one of ours.
func (b envBackend) dropLocal(values map[string]string) (string, int, bool) {
	value := b.value(values)
	if value.Mode != ModeManual || !isLoopbackHost(value.Host) {
		return "", 0, false
	}
	values[envExistedKey], values[envContentsKey] = "", ""
	return value.Host, value.Port, true
}

func environmentValue(contents, key string) string {
	scanner := bufio.NewScanner(strings.NewReader(contents))
	for scanner.Scan() {
		if name, value, found := strings.Cut(strings.TrimSpace(scanner.Text()), "="); found && name == key {
			return value
		}
	}
	return ""
}

func environmentContents(host string, port int, bypass []string) string {
	address := fmt.Sprintf("%s:%d", host, port)
	noProxy := strings.Join(bypass, ",")
	lines := []string{
		"# Written by hx-pxyd; removed when the system proxy is turned off.",
		"http_proxy=http://" + address, "https_proxy=http://" + address, "all_proxy=socks5://" + address,
		"HTTP_PROXY=http://" + address, "HTTPS_PROXY=http://" + address, "ALL_PROXY=socks5://" + address,
		"no_proxy=" + noProxy, "NO_PROXY=" + noProxy,
	}
	return strings.Join(lines, "\n") + "\n"
}

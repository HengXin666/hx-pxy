// Package remote registers remote hx-pxyd servers and resolves how to reach
// their management API: directly over HTTPS or through an OpenSSH local port
// forward the daemon owns (docs/CLIENT_UNIFY.md §6.3). It forwards management
// requests only, never user proxy traffic (AGENTS.md §1, §8).
package remote

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"
	"unicode"
)

// Transport is how the daemon reaches a remote.
type Transport string

const (
	TransportHTTPS Transport = "https"
	TransportSSH   Transport = "ssh"
)

// DefaultRemotePort is the remote daemon's management port on its loopback.
const DefaultRemotePort = 19090

var (
	ErrNotFound = errors.New("remote not found")
	ErrInvalid  = errors.New("invalid remote")
	ErrConflict = errors.New("remote name is taken")
)

// SSHTarget is the tunnel target. Empty user, port and identity file leave
// the choice to the user's ~/.ssh/config.
type SSHTarget struct {
	Host         string `json:"host"`
	Port         int    `json:"port,omitempty"`
	User         string `json:"user,omitempty"`
	IdentityFile string `json:"identity_file,omitempty"`
	RemotePort   int    `json:"remote_port"`
}

// Remote is the public view: the API key is never returned, only its mask.
type Remote struct {
	ID           string      `json:"id"`
	Name         string      `json:"name"`
	Transport    Transport   `json:"transport"`
	URL          string      `json:"url,omitempty"`
	SSH          *SSHTarget  `json:"ssh,omitempty"`
	APIKeyMasked string      `json:"api_key_masked"`
	CreatedAt    time.Time   `json:"created_at"`
	UpdatedAt    time.Time   `json:"updated_at"`
	LastTest     *TestResult `json:"last_test,omitempty"`
}

// Input creates or replaces a remote. APIKey nil keeps the stored key on
// update; an empty string clears it.
type Input struct {
	Name      string     `json:"name"`
	Transport Transport  `json:"transport"`
	URL       string     `json:"url,omitempty"`
	SSH       *SSHTarget `json:"ssh,omitempty"`
	APIKey    *string    `json:"api_key,omitempty"`
}

// normalize validates an input and returns it in stored form.
func (in Input) normalize() (Input, error) {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len(in.Name) > 64 {
		return in, fmt.Errorf("%w: name must be 1-64 characters", ErrInvalid)
	}
	if in.APIKey != nil {
		key := strings.TrimSpace(*in.APIKey)
		if len(key) > 512 || strings.ContainsFunc(key, unicode.IsSpace) {
			return in, fmt.Errorf("%w: api_key must be one token of at most 512 characters", ErrInvalid)
		}
		in.APIKey = &key
	}
	switch in.Transport {
	case TransportHTTPS:
		normalized, err := normalizeURL(in.URL)
		if err != nil {
			return in, err
		}
		in.URL, in.SSH = normalized, nil
	case TransportSSH:
		if in.SSH == nil {
			return in, fmt.Errorf("%w: ssh transport needs ssh.host", ErrInvalid)
		}
		target, err := in.SSH.normalize()
		if err != nil {
			return in, err
		}
		in.URL, in.SSH = "", &target
	default:
		return in, fmt.Errorf("%w: transport must be https or ssh", ErrInvalid)
	}
	return in, nil
}

// normalizeURL accepts an https base URL, or plain http to a loopback host
// (a daemon on this machine or behind the user's own forward). A path prefix
// is kept for daemons served under a sub-path.
func normalizeURL(raw string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Host == "" {
		return "", fmt.Errorf("%w: url must be an absolute https URL", ErrInvalid)
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", fmt.Errorf("%w: url must not carry credentials, a query or a fragment", ErrInvalid)
	}
	switch parsed.Scheme {
	case "https":
	case "http":
		if !loopbackHost(parsed.Hostname()) {
			return "", fmt.Errorf("%w: plain http is only allowed to a loopback host; use https or the ssh transport", ErrInvalid)
		}
	default:
		return "", fmt.Errorf("%w: url scheme must be https", ErrInvalid)
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/")
	parsed.RawPath = ""
	return parsed.String(), nil
}

func loopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// normalize rejects values ssh would read as options: every field reaches
// the ssh command line as its own argument, never through a shell.
func (t SSHTarget) normalize() (SSHTarget, error) {
	t.Host = strings.TrimSpace(t.Host)
	t.User = strings.TrimSpace(t.User)
	t.IdentityFile = strings.TrimSpace(t.IdentityFile)
	if !sshWord(t.Host, 253) {
		return t, fmt.Errorf("%w: ssh.host must be a host name or ~/.ssh/config alias", ErrInvalid)
	}
	if t.User != "" && (!sshWord(t.User, 64) || strings.Contains(t.User, "@")) {
		return t, fmt.Errorf("%w: ssh.user is not a valid user name", ErrInvalid)
	}
	if t.IdentityFile != "" && (!sshWord(t.IdentityFile, 4096) ||
		!(strings.HasPrefix(t.IdentityFile, "/") || strings.HasPrefix(t.IdentityFile, "~/"))) {
		return t, fmt.Errorf("%w: ssh.identity_file must be an absolute path or start with ~/", ErrInvalid)
	}
	if t.Port < 0 || t.Port > 65535 {
		return t, fmt.Errorf("%w: ssh.port must be 1-65535", ErrInvalid)
	}
	if t.RemotePort == 0 {
		t.RemotePort = DefaultRemotePort
	}
	if t.RemotePort < 1 || t.RemotePort > 65535 {
		return t, fmt.Errorf("%w: ssh.remote_port must be 1-65535", ErrInvalid)
	}
	return t, nil
}

func sshWord(value string, limit int) bool {
	return value != "" && len(value) <= limit && !strings.HasPrefix(value, "-") &&
		!strings.ContainsFunc(value, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) })
}

// MaskKey shows the key prefix and its last four characters, enough to tell
// two keys apart; an empty key masks to "".
func MaskKey(key string) string {
	if key == "" {
		return ""
	}
	prefix := ""
	if strings.HasPrefix(key, "hxk_") {
		prefix = "hxk_"
	}
	if len(key)-len(prefix) <= 8 {
		return prefix + "****"
	}
	return prefix + "****" + key[len(key)-4:]
}

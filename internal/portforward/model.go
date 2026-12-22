// Package portforward keeps SSH local port forwards (ssh -N -L) the desktop
// daemon owns: their desired state in SQLite, one supervised OpenSSH process
// per enabled forward, and the adoption of forwards a hand-written systemd
// user unit ran before (docs/CLIENT_API.md §3.8). OpenSSH carries every byte;
// hx-pxy never sits in the data path (AGENTS.md §1, §8).
package portforward

import (
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
	"unicode"
)

var (
	ErrNotFound = errors.New("port forward not found")
	ErrInvalid  = errors.New("invalid port forward")
	// ErrPortTaken: another forward already binds the same local address.
	ErrPortTaken = errors.New("local address already forwarded")
	// ErrTooMany bounds the number of forwards (and of ssh processes).
	ErrTooMany = errors.New("too many port forwards")
)

// MaxForwards caps the stored forwards; each enabled one is an ssh process.
const MaxForwards = 64

// Input creates or replaces a forward.
type Input struct {
	Name string `json:"name"`
	// Target is the ssh destination: host, user@host, user@host:port, or a
	// ~/.ssh/config alias; IPv6 hosts go in brackets.
	Target     string `json:"target"`
	Identity   string `json:"identity"`
	LocalHost  string `json:"localHost"`
	LocalPort  int    `json:"localPort"`
	RemoteHost string `json:"remoteHost"`
	RemotePort int    `json:"remotePort"`
	// Enabled nil means true on create and "keep" on update.
	Enabled *bool  `json:"enabled"`
	Note    string `json:"note"`
}

// Forward is the stored desired state of one forward.
type Forward struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Target     string `json:"target"`
	Identity   string `json:"identity"`
	LocalHost  string `json:"localHost"`
	LocalPort  int    `json:"localPort"`
	RemoteHost string `json:"remoteHost"`
	RemotePort int    `json:"remotePort"`
	Enabled    bool   `json:"enabled"`
	Note       string `json:"note"`
	// AdoptedUnit is the systemd user unit this forward took over; release
	// hands the port back to it.
	AdoptedUnit string    `json:"adoptedUnit"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// State is where a forward's ssh process is.
type State string

const (
	StateStopped  State = "stopped"  // disabled
	StateStarting State = "starting" // ssh runs, the local port does not answer yet
	StateRunning  State = "running"  // ssh runs and the local port accepted a connection
	StateFailed   State = "failed"   // ssh exited; waiting for the next attempt
)

// Status is the live view of one forward's process.
type Status struct {
	State State `json:"state"`
	// Healthy: the last TCP connect to the local port succeeded.
	Healthy bool `json:"healthy"`
	// LastError is the last line ssh wrote to stderr before it exited.
	LastError string    `json:"lastError"`
	Since     time.Time `json:"since"`
	Restarts  int       `json:"restarts"`
	// NextRetryAt is set while failed.
	NextRetryAt *time.Time `json:"nextRetryAt,omitempty"`
}

// View is a forward with its status, the API's list item.
type View struct {
	Forward
	// LocalAddress is the host:port to dial on this machine.
	LocalAddress string `json:"localAddress"`
	Status       Status `json:"status"`
}

// target is a parsed ssh destination.
type target struct {
	User string
	Host string
	Port int
}

// normalize validates an input into stored form. Every field reaches ssh as
// its own argument, never through a shell, and none may read as an option.
func (in Input) normalize() (Input, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.Target = strings.TrimSpace(in.Target)
	in.Identity = strings.TrimSpace(in.Identity)
	in.LocalHost = strings.Trim(strings.TrimSpace(in.LocalHost), "[]")
	in.RemoteHost = strings.Trim(strings.TrimSpace(in.RemoteHost), "[]")
	in.Note = strings.TrimSpace(in.Note)
	if _, err := parseTarget(in.Target); err != nil {
		return in, err
	}
	if in.Identity != "" && (!sshWord(in.Identity, 4096) ||
		!(strings.HasPrefix(in.Identity, "/") || strings.HasPrefix(in.Identity, "~/"))) {
		return in, fmt.Errorf("%w: identity must be an absolute path or start with ~/", ErrInvalid)
	}
	if in.LocalHost == "" {
		in.LocalHost = "127.0.0.1"
	}
	// A forward is a new listener: loopback only (AGENTS.md §7).
	if !loopbackHost(in.LocalHost) {
		return in, fmt.Errorf("%w: localHost must be a loopback address", ErrInvalid)
	}
	if in.RemoteHost == "" {
		in.RemoteHost = "127.0.0.1"
	}
	if !hostWord(in.RemoteHost) {
		return in, fmt.Errorf("%w: remoteHost must be a host name or IP address", ErrInvalid)
	}
	if in.LocalPort < 1 || in.LocalPort > 65535 {
		return in, fmt.Errorf("%w: localPort must be 1-65535", ErrInvalid)
	}
	if in.RemotePort < 1 || in.RemotePort > 65535 {
		return in, fmt.Errorf("%w: remotePort must be 1-65535", ErrInvalid)
	}
	if in.Name == "" {
		in.Name = fmt.Sprintf("%s:%d", hostOnly(in.Target), in.RemotePort)
	}
	if len([]rune(in.Name)) > 64 || strings.ContainsFunc(in.Name, unicode.IsControl) {
		return in, fmt.Errorf("%w: name must be at most 64 characters", ErrInvalid)
	}
	if len([]rune(in.Note)) > 500 {
		return in, fmt.Errorf("%w: note must be at most 500 characters", ErrInvalid)
	}
	return in, nil
}

// parseTarget reads user@host[:port]; a bare IPv6 host needs brackets when
// a port follows.
func parseTarget(raw string) (target, error) {
	invalid := fmt.Errorf("%w: target must be host, user@host or user@host:port", ErrInvalid)
	var t target
	rest := raw
	if at := strings.LastIndex(rest, "@"); at >= 0 {
		t.User, rest = rest[:at], rest[at+1:]
		if !sshWord(t.User, 64) || strings.Contains(t.User, "@") {
			return target{}, invalid
		}
	}
	switch {
	case strings.HasPrefix(rest, "["):
		end := strings.Index(rest, "]")
		if end < 0 {
			return target{}, invalid
		}
		t.Host, rest = rest[1:end], rest[end+1:]
		if rest != "" && !strings.HasPrefix(rest, ":") {
			return target{}, invalid
		}
		rest = strings.TrimPrefix(rest, ":")
	case strings.Count(rest, ":") == 1:
		t.Host, rest, _ = strings.Cut(rest, ":")
	case strings.Count(rest, ":") > 1:
		// a bare IPv6 address, no port
		t.Host, rest = rest, ""
	default:
		t.Host, rest = rest, ""
	}
	if rest != "" {
		port, err := strconv.Atoi(rest)
		if err != nil || port < 1 || port > 65535 {
			return target{}, invalid
		}
		t.Port = port
	}
	if !hostWord(t.Host) {
		return target{}, invalid
	}
	return t, nil
}

func (t target) String() string {
	host := t.Host
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	out := host
	if t.User != "" {
		out = t.User + "@" + host
	}
	if t.Port != 0 {
		out += ":" + strconv.Itoa(t.Port)
	}
	return out
}

func hostOnly(raw string) string {
	t, err := parseTarget(raw)
	if err != nil {
		return raw
	}
	return t.Host
}

// LocalAddress is the dialable local host:port of a forward.
func (f Forward) LocalAddress() string {
	return net.JoinHostPort(f.LocalHost, strconv.Itoa(f.LocalPort))
}

// spec is what the ssh command line depends on; a change restarts ssh.
type spec struct {
	Target     string
	Identity   string
	LocalHost  string
	LocalPort  int
	RemoteHost string
	RemotePort int
}

func (f Forward) spec() spec {
	return spec{f.Target, f.Identity, f.LocalHost, f.LocalPort, f.RemoteHost, f.RemotePort}
}

// sshArguments builds the argument vector. The host comes after "--" so no
// field can be read as an option.
func (s spec) sshArguments() []string {
	t, _ := parseTarget(s.Target)
	arguments := []string{
		"-N", "-T",
		"-o", "BatchMode=yes",
		"-o", "ExitOnForwardFailure=yes",
		"-o", "ConnectTimeout=10",
		"-o", "ServerAliveInterval=15",
		"-o", "ServerAliveCountMax=3",
		"-L", bracket(s.LocalHost) + ":" + strconv.Itoa(s.LocalPort) + ":" + bracket(s.RemoteHost) + ":" + strconv.Itoa(s.RemotePort),
	}
	if t.Port != 0 {
		arguments = append(arguments, "-p", strconv.Itoa(t.Port))
	}
	if t.User != "" {
		arguments = append(arguments, "-l", t.User)
	}
	if s.Identity != "" {
		arguments = append(arguments, "-i", s.Identity)
	}
	return append(arguments, "--", t.Host)
}

func bracket(host string) string {
	if strings.Contains(host, ":") {
		return "[" + host + "]"
	}
	return host
}

func loopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// hostWord accepts host names, ~/.ssh/config aliases and IP literals.
func hostWord(value string) bool {
	if !sshWord(value, 253) {
		return false
	}
	return !strings.ContainsAny(value, "@/[]\"'`$\\")
}

func sshWord(value string, limit int) bool {
	return value != "" && len(value) <= limit && !strings.HasPrefix(value, "-") &&
		!strings.ContainsFunc(value, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) })
}

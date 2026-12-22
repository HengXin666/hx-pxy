package portforward

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Units reads the systemd user units that run `ssh -N -L` and drives
// `systemctl --user` for their adoption.
type Units struct {
	// Dir is the user unit directory, normally ~/.config/systemd/user.
	Dir string
	// Systemctl runs `systemctl --user <args>` and returns its stdout.
	Systemctl func(ctx context.Context, args ...string) (string, error)
}

const (
	maxUnitFiles    = 256
	maxUnitFileSize = 64 << 10
	systemctlLimit  = 15 * time.Second
)

// DefaultUnits is $XDG_CONFIG_HOME/systemd/user (or ~/.config/systemd/user)
// and the real systemctl.
func DefaultUnits() (*Units, error) {
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		base = filepath.Join(home, ".config")
	}
	return &Units{Dir: filepath.Join(base, "systemd", "user"), Systemctl: runSystemctl}, nil
}

func runSystemctl(ctx context.Context, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, systemctlLimit)
	defer cancel()
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, "systemctl", append([]string{"--user"}, args...)...)
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if err != nil {
		return strings.TrimSpace(stdout.String()), fmt.Errorf("systemctl --user %s: %v: %s",
			strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(stdout.String()), nil
}

// Candidate is one unit whose ExecStart is an ssh local forward.
type Candidate struct {
	Unit       string `json:"unit"`
	Path       string `json:"path"`
	Name       string `json:"name"`
	Target     string `json:"target"`
	Identity   string `json:"identity"`
	LocalHost  string `json:"localHost"`
	LocalPort  int    `json:"localPort"`
	RemoteHost string `json:"remoteHost"`
	RemotePort int    `json:"remotePort"`
	// Active and UnitEnabled are what systemctl reports for the unit now.
	Active      bool `json:"active"`
	UnitEnabled bool `json:"unitEnabled"`
	// Supported is false when hx-pxy cannot run the same forward; Reason says why.
	Supported bool   `json:"supported"`
	Reason    string `json:"reason,omitempty"`
}

func (c Candidate) input(enabled bool) Input {
	return Input{Name: c.Name, Target: c.Target, Identity: c.Identity, LocalHost: c.LocalHost, LocalPort: c.LocalPort,
		RemoteHost: c.RemoteHost, RemotePort: c.RemotePort, Enabled: &enabled,
		Note: "接管自 systemd 用户单元 " + c.Unit}
}

// Scan parses every *.service in Dir; units without an ssh local forward
// are left out. A missing directory finds nothing.
func (u *Units) Scan(ctx context.Context) ([]Candidate, error) {
	entries, err := os.ReadDir(u.Dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read systemd user units: %w", err)
	}
	names := make([]string, 0)
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".service") && !strings.Contains(entry.Name(), "@") {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	if len(names) > maxUnitFiles {
		names = names[:maxUnitFiles]
	}
	candidates := make([]Candidate, 0)
	for _, name := range names {
		candidate, ok := u.read(name)
		if !ok {
			continue
		}
		u.fillState(ctx, &candidate)
		candidates = append(candidates, candidate)
	}
	return candidates, nil
}

// Candidate parses one unit by name.
func (u *Units) Candidate(ctx context.Context, unit string) (Candidate, error) {
	if unit != filepath.Base(unit) || !strings.HasSuffix(unit, ".service") || strings.HasPrefix(unit, "-") {
		return Candidate{}, fmt.Errorf("%w: %q is not a user service unit name", ErrInvalid, unit)
	}
	candidate, ok := u.read(unit)
	if !ok {
		return Candidate{}, fmt.Errorf("%w: unit %s has no ssh local forward", ErrInvalid, unit)
	}
	u.fillState(ctx, &candidate)
	return candidate, nil
}

func (u *Units) read(unit string) (Candidate, bool) {
	path := filepath.Join(u.Dir, unit)
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxUnitFileSize {
		return Candidate{}, false
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return Candidate{}, false
	}
	candidate, ok := parseUnit(content)
	if !ok {
		return Candidate{}, false
	}
	candidate.Unit, candidate.Path = unit, path
	candidate.Name = strings.TrimSuffix(unit, ".service")
	return candidate, true
}

func (u *Units) fillState(ctx context.Context, candidate *Candidate) {
	if u.Systemctl == nil {
		return
	}
	active, _ := u.Systemctl(ctx, "is-active", candidate.Unit)
	enabled, _ := u.Systemctl(ctx, "is-enabled", candidate.Unit)
	candidate.Active = active == "active"
	candidate.UnitEnabled = enabled == "enabled"
}

// parseUnit finds the [Service] ExecStart and reads it as an ssh command.
func parseUnit(content []byte) (Candidate, bool) {
	execStarts := make([]string, 0, 1)
	section := ""
	scanner := bufio.NewScanner(bytes.NewReader(content))
	var pending strings.Builder
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasSuffix(line, "\\") {
			pending.WriteString(strings.TrimSuffix(line, "\\"))
			pending.WriteString(" ")
			continue
		}
		pending.WriteString(line)
		line = strings.TrimSpace(pending.String())
		pending.Reset()
		switch {
		case line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";"):
		case strings.HasPrefix(line, "["):
			section = line
		case section == "[Service]":
			key, value, found := strings.Cut(line, "=")
			if found && strings.TrimSpace(key) == "ExecStart" && strings.TrimSpace(value) != "" {
				execStarts = append(execStarts, strings.TrimSpace(value))
			}
		}
	}
	if len(execStarts) == 0 {
		return Candidate{}, false
	}
	words, err := splitCommand(strings.TrimLeft(execStarts[0], "-@:+!"))
	if err != nil || len(words) == 0 || filepath.Base(words[0]) != "ssh" {
		return Candidate{}, false
	}
	candidate, ok := parseSSH(words[1:])
	if ok && len(execStarts) > 1 {
		candidate.Supported, candidate.Reason = false, "unit has more than one ExecStart"
	}
	return candidate, ok
}

// sshFlagsWithValue are the ssh options that take an argument (ssh(1)).
const sshFlagsWithValue = "BbcDEeFIiJLlmOopQRSWw"

// sshOptionsKept are the -o options the supervisor sets itself or that do
// not change where the forward goes.
var sshOptionsKept = map[string]bool{
	"batchmode": true, "exitonforwardfailure": true, "serveraliveinterval": true, "serveralivecountmax": true,
	"connecttimeout": true, "stricthostkeychecking": true, "tcpkeepalive": true, "loglevel": true,
}

// parseSSH reads an ssh argument vector that holds -N and one -L. Anything
// hx-pxy would not reproduce makes the candidate unsupported, with a reason.
func parseSSH(args []string) (Candidate, bool) {
	var candidate Candidate
	var forwards []string
	var user, port, destination string
	noCommand := false
	unsupported := make([]string, 0)
	for index := 0; index < len(args); index++ {
		arg := args[index]
		if destination != "" {
			unsupported = append(unsupported, "remote command")
			break
		}
		if arg == "--" {
			if index+1 < len(args) {
				destination = args[index+1]
				index++
			}
			continue
		}
		if !strings.HasPrefix(arg, "-") || len(arg) < 2 {
			destination = arg
			continue
		}
		flags := arg[1:]
		for position := 0; position < len(flags); position++ {
			flag := flags[position]
			if !strings.ContainsRune(sshFlagsWithValue, rune(flag)) {
				if flag == 'N' {
					noCommand = true
				}
				continue
			}
			value := flags[position+1:]
			if value == "" {
				if index+1 >= len(args) {
					return Candidate{}, false
				}
				index++
				value = args[index]
			}
			switch flag {
			case 'L':
				forwards = append(forwards, value)
			case 'l':
				user = value
			case 'p':
				port = value
			case 'i':
				candidate.Identity = value
			case 'o':
				key, _, _ := strings.Cut(value, "=")
				if !sshOptionsKept[strings.ToLower(strings.TrimSpace(key))] {
					unsupported = append(unsupported, "-o "+value)
				}
			default:
				unsupported = append(unsupported, "-"+string(flag))
			}
			break
		}
	}
	if !noCommand || len(forwards) == 0 || destination == "" {
		return Candidate{}, false
	}
	candidate.Supported = true
	if len(forwards) > 1 {
		unsupported = append(unsupported, "more than one -L")
	}
	if !parseForwardSpec(forwards[0], &candidate) {
		unsupported = append(unsupported, "-L "+forwards[0])
	}
	candidate.Target = destinationTarget(destination, user, port)
	if _, err := parseTarget(candidate.Target); err != nil {
		unsupported = append(unsupported, "destination "+destination)
	}
	if len(unsupported) > 0 {
		candidate.Supported, candidate.Reason = false, "unsupported: "+strings.Join(unsupported, ", ")
	}
	return candidate, true
}

// parseForwardSpec reads [bind:]port:host:hostport; IPv6 in brackets.
func parseForwardSpec(value string, candidate *Candidate) bool {
	parts := splitForward(value)
	switch len(parts) {
	case 3:
		parts = append([]string{"127.0.0.1"}, parts...)
	case 4:
		if parts[0] == "" || parts[0] == "localhost" {
			parts[0] = "127.0.0.1"
		}
	default:
		return false
	}
	localPort, err1 := strconv.Atoi(parts[1])
	remotePort, err2 := strconv.Atoi(parts[3])
	if err1 != nil || err2 != nil {
		return false
	}
	candidate.LocalHost, candidate.LocalPort = parts[0], localPort
	candidate.RemoteHost, candidate.RemotePort = parts[2], remotePort
	return true
}

// splitForward splits on colons outside brackets.
func splitForward(value string) []string {
	parts := make([]string, 0, 4)
	var current strings.Builder
	depth := 0
	for _, r := range value {
		switch {
		case r == '[':
			depth++
		case r == ']':
			depth--
		case r == ':' && depth == 0:
			parts = append(parts, current.String())
			current.Reset()
		default:
			current.WriteRune(r)
		}
	}
	return append(parts, current.String())
}

// destinationTarget folds -l and -p into user@host[:port]; ssh://
// destinations are read the same way.
func destinationTarget(destination, user, port string) string {
	destination = strings.TrimPrefix(destination, "ssh://")
	t := target{}
	rest := destination
	if at := strings.LastIndex(rest, "@"); at >= 0 {
		t.User, rest = rest[:at], rest[at+1:]
	}
	if user != "" && t.User == "" {
		t.User = user
	}
	parsed, err := parseTarget(rest)
	if err != nil {
		return destination
	}
	t.Host, t.Port = parsed.Host, parsed.Port
	if t.Port == 0 && port != "" {
		t.Port, _ = strconv.Atoi(port)
	}
	return t.String()
}

// splitCommand splits a systemd command line: whitespace separates words,
// single and double quotes group them, a backslash escapes one character.
func splitCommand(line string) ([]string, error) {
	words := make([]string, 0)
	var current strings.Builder
	inWord := false
	var quote rune
	escaped := false
	for _, r := range line {
		switch {
		case escaped:
			current.WriteRune(r)
			escaped = false
		case r == '\\':
			escaped, inWord = true, true
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				current.WriteRune(r)
			}
		case r == '"' || r == '\'':
			quote, inWord = r, true
		case r == ' ' || r == '\t':
			if inWord {
				words = append(words, current.String())
				current.Reset()
				inWord = false
			}
		default:
			current.WriteRune(r)
			inWord = true
		}
	}
	if quote != 0 || escaped {
		return nil, errors.New("unterminated quote")
	}
	if inWord {
		words = append(words, current.String())
	}
	return words, nil
}

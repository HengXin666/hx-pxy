package main

import (
	"bufio"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"
)

// ---- the remote terminal (docs/CLIENT_API.md §7.4) and remote update ----
// POST /remotes/{id}/terminal/session takes the code 123456; until then the passthrough's terminal/* answers 403
// remote_terminal_requires_two_factor_verification. terminal/ws is a fake shell over a minimal RFC 6455 server
// (standard library only): pwd, cd, ls, echo, whoami, uname, clear, with the directory kept per remote so a
// reconnect resumes in it. POST /mock/terminal/drop cuts every terminal connection; /mock/terminal/reset forgets
// sessions, directories and versions. POST system/update through the passthrough moves the remote's version one
// patch up a second later, like an installer restarting the daemon.

const mockTwoFactorCode = "123456"

type terminals struct {
	mu       sync.Mutex
	verified map[string]bool
	cwd      map[string]string
	conns    map[net.Conn]bool
}

func newTerminals() *terminals {
	return &terminals{verified: map[string]bool{}, cwd: map[string]string{}, conns: map[net.Conn]bool{}}
}

func (s *server) terminalRoutes(m *http.ServeMux) {
	ts := s.terminals
	m.HandleFunc("POST "+serverPrefix+"/remotes/{id}/terminal/session", func(w http.ResponseWriter, q *http.Request) {
		body := decode(q)
		if code, _ := body["code"].(string); strings.TrimSpace(code) != mockTwoFactorCode {
			writeErr(w, 422, "invalid_two_factor_code", "the two-factor authentication code is invalid")
			return
		}
		ts.mu.Lock()
		ts.verified[q.PathValue("id")] = true
		ts.mu.Unlock()
		writeJSON(w, obj{"status": "verified", "expires_at": time.Now().Add(12 * time.Hour).UTC().Format(time.RFC3339)})
	})
	m.HandleFunc("DELETE "+serverPrefix+"/remotes/{id}/terminal/session", func(w http.ResponseWriter, q *http.Request) {
		ts.mu.Lock()
		delete(ts.verified, q.PathValue("id"))
		ts.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	m.HandleFunc("POST /mock/terminal/drop", func(w http.ResponseWriter, _ *http.Request) {
		ts.mu.Lock()
		for c := range ts.conns {
			_ = c.Close()
		}
		ts.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	m.HandleFunc("POST /mock/terminal/reset", func(w http.ResponseWriter, _ *http.Request) {
		ts.mu.Lock()
		ts.verified, ts.cwd = map[string]bool{}, map[string]string{}
		ts.mu.Unlock()
		s.remotes.mu.Lock()
		s.remotes.tests["remote-tokyo"]["version"] = "1.9.0"
		s.remotes.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
}

// remotePassthrough answers the passthrough paths that are the remote's own rather than this mock's routes.
func (s *server) remotePassthrough(w http.ResponseWriter, q *http.Request, id, rest string) bool {
	if rest == "system/update" && q.Method == http.MethodPost {
		go func() {
			time.Sleep(time.Second)
			s.remotes.mu.Lock()
			defer s.remotes.mu.Unlock()
			if t := s.remotes.tests[id]; t != nil {
				t["version"] = nextPatch(fmt.Sprint(t["version"]))
			}
		}()
		w.WriteHeader(http.StatusAccepted)
		writeJSON(w, obj{"accepted": true})
		return true
	}
	if rest != "terminal" && !strings.HasPrefix(rest, "terminal/") {
		return false
	}
	ts := s.terminals
	ts.mu.Lock()
	verified := ts.verified[id]
	ts.mu.Unlock()
	switch {
	case !verified:
		writeErr(w, 403, "remote_terminal_requires_two_factor_verification", "enter a current two-factor code of the remote")
	case rest == "terminal/status":
		writeJSON(w, obj{"enabled": true, "two_factor_configured": true, "two_factor_enabled": true, "two_factor_verified": true,
			"two_factor_verification_ttl_seconds": 900})
	case rest == "terminal/ws":
		ts.shell(w, q, strings.TrimPrefix(id, "remote-"), id)
	default:
		writeErr(w, 404, "not_found", "not in the mock")
	}
	return true
}

func nextPatch(version string) string {
	i := strings.LastIndex(version, ".")
	var n int
	if _, err := fmt.Sscanf(version[i+1:], "%d", &n); i < 0 || err != nil {
		return version + ".1"
	}
	return fmt.Sprintf("%s.%d", version[:i], n+1)
}

func (ts *terminals) shell(w http.ResponseWriter, q *http.Request, host, id string) {
	key := q.Header.Get("Sec-WebSocket-Key")
	if !strings.EqualFold(q.Header.Get("Upgrade"), "websocket") || key == "" {
		writeErr(w, 400, "invalid_request", "terminal/ws is a WebSocket")
		return
	}
	conn, rw, err := http.NewResponseController(w).Hijack()
	if err != nil {
		return
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Time{})
	sum := sha1.Sum([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	fmt.Fprintf(rw, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: %s\r\n\r\n",
		base64.StdEncoding.EncodeToString(sum[:]))
	if rw.Flush() != nil {
		return
	}
	ts.mu.Lock()
	ts.conns[conn] = true
	cwd := ts.cwd[id]
	ts.mu.Unlock()
	defer func() {
		ts.mu.Lock()
		delete(ts.conns, conn)
		ts.mu.Unlock()
	}()
	if cwd == "" {
		cwd = "/root"
	}
	var wmu sync.Mutex
	send := func(op byte, payload []byte) {
		wmu.Lock()
		defer wmu.Unlock()
		writeFrame(conn, op, payload)
	}
	control := func(v obj) { b, _ := json.Marshal(v); send(1, b) }
	out := func(s string) { send(2, []byte(s)) }
	prompt := func() {
		shown := cwd
		if shown == "/root" || strings.HasPrefix(shown, "/root/") {
			shown = "~" + strings.TrimPrefix(shown, "/root")
		}
		out("\x1b]0;root@" + host + ": " + shown + "\x07\x1b[01;32mroot@" + host + "\x1b[00m:\x1b[01;34m" + shown + "\x1b[00m# ")
	}
	control(obj{"type": "mode", "echo": true, "canonical": true})
	control(obj{"type": "cwd", "cwd": cwd})
	out("Welcome to Ubuntu 24.04.1 LTS (GNU/Linux 6.8.0-49-generic x86_64)\r\n\r\nLast login: Sat Dec 19 22:41:07 2026 from 10.8.0.2\r\n")
	prompt()
	line := []rune{}
	run := func(command string) {
		fields := strings.Fields(command)
		switch {
		case len(fields) == 0:
		case fields[0] == "pwd":
			out(cwd + "\r\n")
		case fields[0] == "cd":
			target := "/root"
			if len(fields) > 1 {
				target = fields[1]
			}
			if !strings.HasPrefix(target, "/") {
				target = path.Join(cwd, target)
			}
			cwd = path.Clean(target)
			ts.mu.Lock()
			ts.cwd[id] = cwd
			ts.mu.Unlock()
			control(obj{"type": "cwd", "cwd": cwd})
		case fields[0] == "ls":
			out("\x1b[01;34mbackups\x1b[0m  config.yaml  hx-pxy.db  hx-pxy.db-wal  \x1b[01;32minstall.sh\x1b[0m  \x1b[01;34mmihomo\x1b[0m\r\n")
		case fields[0] == "echo":
			out(strings.TrimSpace(strings.TrimPrefix(command, "echo")) + "\r\n")
		case fields[0] == "whoami":
			out("root\r\n")
		case fields[0] == "uname":
			out("Linux " + host + " 6.8.0-49-generic #49-Ubuntu SMP x86_64 GNU/Linux\r\n")
		case fields[0] == "clear":
			out("\x1b[H\x1b[2J")
		default:
			out("bash: " + fields[0] + ": command not found\r\n")
		}
	}
	reader := rw.Reader
	for {
		op, payload, err := readFrame(reader)
		if err != nil || op == 8 {
			return
		}
		if op == 9 {
			send(10, payload)
			continue
		}
		var message struct{ Type, Data string }
		if op != 1 || json.Unmarshal(payload, &message) != nil {
			continue
		}
		switch message.Type {
		case "ping":
			control(obj{"type": "pong"})
		case "input":
			for _, r := range message.Data {
				switch r {
				case '\r':
					out("\r\n")
					run(string(line))
					line = line[:0]
					prompt()
				case 0x7f, '\b':
					if len(line) > 0 {
						line = line[:len(line)-1]
						out("\b \b")
					}
				case 0x03:
					out("^C\r\n")
					line = line[:0]
					prompt()
				default:
					if r >= 0x20 {
						line = append(line, r)
						out(string(r))
					}
				}
			}
		}
	}
}

// readFrame reads one client frame (masked, at most 1 MiB) and unmasks it.
func readFrame(r *bufio.Reader) (byte, []byte, error) {
	var head [2]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return 0, nil, err
	}
	n := uint64(head[1] & 0x7f)
	switch n {
	case 126:
		var ext [2]byte
		if _, err := io.ReadFull(r, ext[:]); err != nil {
			return 0, nil, err
		}
		n = uint64(binary.BigEndian.Uint16(ext[:]))
	case 127:
		var ext [8]byte
		if _, err := io.ReadFull(r, ext[:]); err != nil {
			return 0, nil, err
		}
		n = binary.BigEndian.Uint64(ext[:])
	}
	if n > 1<<20 {
		return 0, nil, fmt.Errorf("frame of %d bytes", n)
	}
	var mask [4]byte
	if head[1]&0x80 != 0 {
		if _, err := io.ReadFull(r, mask[:]); err != nil {
			return 0, nil, err
		}
	}
	payload := make([]byte, n)
	if _, err := io.ReadFull(r, payload); err != nil {
		return 0, nil, err
	}
	for i := range payload {
		payload[i] ^= mask[i%4]
	}
	return head[0] & 0x0f, payload, nil
}

func writeFrame(w io.Writer, op byte, payload []byte) {
	head := []byte{0x80 | op}
	switch n := len(payload); {
	case n < 126:
		head = append(head, byte(n))
	case n < 1<<16:
		head = append(head, 126, byte(n>>8), byte(n))
	default:
		head = append(head, 127)
		head = binary.BigEndian.AppendUint64(head, uint64(n))
	}
	_, _ = w.Write(append(head, payload...))
}

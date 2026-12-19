package remote

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The ssh transport: the daemon runs the system OpenSSH client as
// `ssh -N -L 127.0.0.1:<free>:127.0.0.1:<remote_port> host`, so the user's
// ~/.ssh/config, known_hosts and agent apply and hx-pxy implements no SSH.
// At most one tunnel per remote; it closes after IdleTimeout with no request
// in flight, when its remote changes, and when the daemon stops.

const (
	// IdleTimeout closes a tunnel no request used for this long.
	IdleTimeout = 10 * time.Minute
	// tunnelReadyTimeout bounds connecting and authenticating.
	tunnelReadyTimeout = 20 * time.Second
	stderrTail         = 2048
)

// errTunnelClosed reports a tunnel that was stopped while it started.
var errTunnelClosed = errors.New("ssh tunnel closed")

type tunnelManager struct {
	command string
	idle    time.Duration
	logger  *slog.Logger

	mu      sync.Mutex
	tunnels map[string]*tunnel
	closed  bool
}

// tunnel is one ssh process. ready closes once start finished; err and port
// are set before that. done closes when the process exits.
type tunnel struct {
	target SSHTarget
	ready  chan struct{}
	err    error
	port   int

	users int
	timer *time.Timer

	stopMu  sync.Mutex
	stopped bool
	cmd     *exec.Cmd
	done    chan struct{}
	stderr  *tailBuffer
}

func newTunnelManager(command string, idle time.Duration, logger *slog.Logger) *tunnelManager {
	return &tunnelManager{command: command, idle: idle, logger: logger, tunnels: make(map[string]*tunnel)}
}

// acquire returns the local port forwarding to the remote's management port.
// The caller must call release when its request ends.
func (m *tunnelManager) acquire(ctx context.Context, id string, target SSHTarget) (int, func(), error) {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return 0, nil, errTunnelClosed
	}
	current := m.tunnels[id]
	if current != nil && (current.target != target || current.exited()) {
		m.dropLocked(id, current)
		current = nil
	}
	starter := current == nil
	if starter {
		current = &tunnel{target: target, ready: make(chan struct{}), done: make(chan struct{})}
		m.tunnels[id] = current
	}
	current.users++
	if current.timer != nil {
		current.timer.Stop()
		current.timer = nil
	}
	m.mu.Unlock()

	release := m.releaser(id, current)
	if starter {
		current.port, current.err = m.start(current)
		close(current.ready)
	}
	select {
	case <-current.ready:
	case <-ctx.Done():
		release()
		return 0, nil, ctx.Err()
	}
	if current.err != nil {
		release()
		m.mu.Lock()
		if m.tunnels[id] == current {
			m.dropLocked(id, current)
		}
		m.mu.Unlock()
		return 0, nil, current.err
	}
	return current.port, release, nil
}

func (m *tunnelManager) releaser(id string, t *tunnel) func() {
	var once sync.Once
	return func() {
		once.Do(func() {
			m.mu.Lock()
			defer m.mu.Unlock()
			t.users--
			if t.users > 0 || m.tunnels[id] != t {
				return
			}
			t.timer = time.AfterFunc(m.idle, func() { m.expire(id, t) })
		})
	}
}

func (m *tunnelManager) expire(id string, t *tunnel) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.tunnels[id] == t && t.users == 0 {
		m.logger.Info("remote ssh tunnel idle, closing", "remote_id", id)
		m.dropLocked(id, t)
	}
}

func (m *tunnelManager) dropLocked(id string, t *tunnel) {
	delete(m.tunnels, id)
	if t.timer != nil {
		t.timer.Stop()
		t.timer = nil
	}
	t.stop()
}

// close stops the tunnel of one remote, if any.
func (m *tunnelManager) close(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if t := m.tunnels[id]; t != nil {
		m.dropLocked(id, t)
	}
}

// closeAll stops every tunnel and refuses new ones; the daemon calls it on exit.
func (m *tunnelManager) closeAll() {
	m.mu.Lock()
	m.closed = true
	tunnels := m.tunnels
	m.tunnels = make(map[string]*tunnel)
	m.mu.Unlock()
	for _, t := range tunnels {
		if t.timer != nil {
			t.timer.Stop()
		}
		t.stop()
		<-t.ready
		t.wait()
	}
}

// count is the number of live tunnels, for tests.
func (m *tunnelManager) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.tunnels)
}

// start runs ssh and waits until the forwarded port accepts connections.
func (m *tunnelManager) start(t *tunnel) (int, error) {
	port, err := freeLoopbackPort()
	if err != nil {
		return 0, fmt.Errorf("pick a local port for the ssh tunnel: %w", err)
	}
	cmd := exec.Command(m.command, sshArguments(t.target, port)...)
	t.stderr = &tailBuffer{limit: stderrTail}
	cmd.Stderr = t.stderr
	configureTunnelProcess(cmd)

	t.stopMu.Lock()
	if t.stopped {
		t.stopMu.Unlock()
		close(t.done)
		return 0, errTunnelClosed
	}
	if err := cmd.Start(); err != nil {
		t.stopMu.Unlock()
		close(t.done)
		return 0, fmt.Errorf("start ssh: %w", err)
	}
	t.cmd = cmd
	t.stopMu.Unlock()
	go func() {
		_ = cmd.Wait()
		close(t.done)
	}()
	m.logger.Info("remote ssh tunnel starting", "host", t.target.Host, "local_port", port, "remote_port", t.target.RemotePort)

	deadline := time.NewTimer(tunnelReadyTimeout)
	defer deadline.Stop()
	poll := time.NewTicker(100 * time.Millisecond)
	defer poll.Stop()
	address := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	for {
		select {
		case <-t.done:
			return 0, fmt.Errorf("ssh exited: %s", t.stderr.text())
		case <-deadline.C:
			t.stop()
			return 0, fmt.Errorf("ssh tunnel not ready after %s: %s", tunnelReadyTimeout, t.stderr.text())
		case <-poll.C:
			connection, err := net.DialTimeout("tcp", address, time.Second)
			if err == nil {
				_ = connection.Close()
				return port, nil
			}
		}
	}
}

func (t *tunnel) stop() {
	t.stopMu.Lock()
	defer t.stopMu.Unlock()
	t.stopped = true
	if t.cmd != nil && t.cmd.Process != nil {
		_ = t.cmd.Process.Kill()
	}
}

// wait blocks until the process exited (or never started).
func (t *tunnel) wait() {
	t.stopMu.Lock()
	started := t.cmd != nil
	t.stopMu.Unlock()
	if started {
		<-t.done
	}
}

func (t *tunnel) exited() bool {
	select {
	case <-t.ready:
	default:
		return false
	}
	select {
	case <-t.done:
		return true
	default:
		return false
	}
}

// sshArguments builds the argument vector; the host comes after "--" so no
// field can be read as an option (fields are validated too, remote.go).
func sshArguments(target SSHTarget, localPort int) []string {
	arguments := []string{
		"-N", "-T",
		"-o", "BatchMode=yes",
		"-o", "ExitOnForwardFailure=yes",
		"-o", "ConnectTimeout=10",
		"-o", "ServerAliveInterval=15",
		"-o", "ServerAliveCountMax=3",
		"-L", fmt.Sprintf("127.0.0.1:%d:127.0.0.1:%d", localPort, target.RemotePort),
	}
	if target.Port != 0 {
		arguments = append(arguments, "-p", strconv.Itoa(target.Port))
	}
	if target.User != "" {
		arguments = append(arguments, "-l", target.User)
	}
	if target.IdentityFile != "" {
		arguments = append(arguments, "-i", target.IdentityFile)
	}
	return append(arguments, "--", target.Host)
}

func freeLoopbackPort() (int, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port, nil
}

// tailBuffer keeps the last limit bytes ssh wrote to stderr.
type tailBuffer struct {
	mu    sync.Mutex
	limit int
	data  []byte
}

func (b *tailBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.data = append(b.data, p...)
	if len(b.data) > b.limit {
		b.data = append([]byte(nil), b.data[len(b.data)-b.limit:]...)
	}
	return len(p), nil
}

func (b *tailBuffer) text() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	text := strings.TrimSpace(string(b.data))
	if text == "" {
		return "no output"
	}
	return text
}

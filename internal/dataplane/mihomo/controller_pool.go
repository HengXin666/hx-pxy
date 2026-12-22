package mihomo

import (
	"context"
	"net"
	"net/http"
	"sync"
	"time"
)

// controllerPool is the one HTTP transport every call to the Manager's
// control socket shares, so calls reuse keep-alive connections instead of
// dialing and tearing one down each time. It is rebuilt when the socket path
// changes and on reset, because a kept connection stays with the process that
// accepted it even after another one binds the same path. Its own lock keeps
// it usable by callers that hold Manager.mu.
/*
控制器连接复用
#95 R21
*/
type controllerPool struct {
	mu        sync.Mutex
	socket    string
	transport *http.Transport
}

// controllerIdleConns bounds the kept connections: node probes run at most
// 16 at a time (systemsettings ProbeConcurrency).
const controllerIdleConns = 16

// client answers an HTTP client on the shared transport for socketPath with
// a per-call timeout.
func (p *controllerPool) client(socketPath string, timeout time.Duration) *http.Client {
	p.mu.Lock()
	if p.transport == nil || p.socket != socketPath {
		if p.transport != nil {
			p.transport.CloseIdleConnections()
		}
		p.socket = socketPath
		p.transport = newControllerTransport(socketPath)
	}
	transport := p.transport
	p.mu.Unlock()
	return &http.Client{Transport: transport, Timeout: timeout}
}

// reset drops the transport, so the next call dials whoever serves the
// socket now; a call still in flight keeps its connection until it ends.
func (p *controllerPool) reset() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.transport != nil {
		p.transport.CloseIdleConnections()
		p.transport = nil
	}
}

// newControllerTransport dials socketPath for every request, whatever the
// URL's host.
func newControllerTransport(socketPath string) *http.Transport {
	return &http.Transport{
		Proxy: nil,
		DialContext: func(dialContext context.Context, _, _ string) (net.Conn, error) {
			var dialer net.Dialer
			return dialer.DialContext(dialContext, "unix", socketPath)
		},
		MaxIdleConnsPerHost: controllerIdleConns,
		IdleConnTimeout:     30 * time.Second,
	}
}

// controllerClient answers a client for the control socket with a per-call
// timeout; see controllerPool.
func (m *Manager) controllerClient(socketPath string, timeout time.Duration) *http.Client {
	return m.controllerHTTP.client(socketPath, timeout)
}

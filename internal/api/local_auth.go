package api

import (
	"crypto/subtle"
	"net/http"
	"strings"

	"github.com/HengXin666/hx-pxy/internal/auth"
)

// The local token (client-token in the data directory) is the desktop
// administrator credential: a caller on this machine that can read the file
// is the machine's owner. It is honoured for every /api/v1/* route except the
// terminal family, and only from a direct loopback connection.
// See docs/CLIENT_UNIFY.md §6.2, docs/CLIENT_API.md §1 and
// .agents/notes/implemented/architecture/2026-12-19-client-layer-on-server.md.

// forwardingHeaders mark a request relayed by a proxy. A reverse proxy on the
// same host (nginx, Caddy, an SSH tunnel endpoint) connects from loopback, so
// RemoteAddr alone cannot tell a local caller from a relayed remote one; a
// relayed request never counts as local, whatever its address.
var forwardingHeaders = []string{"X-Forwarded-For", "X-Real-Ip", "Forwarded", "X-Forwarded-Host"}

// localCaller reports a request that came straight from this machine.
func localCaller(request *http.Request) bool {
	if !loopbackRemote(request.RemoteAddr) {
		return false
	}
	for _, header := range forwardingHeaders {
		if _, present := request.Header[http.CanonicalHeaderKey(header)]; present {
			return false
		}
	}
	return true
}

// localTokenRoute reports a route the local token may open. Terminal routes
// carry root-shell authority and keep their own 2FA session gate.
func localTokenRoute(path string) bool {
	return strings.HasPrefix(path, "/api/v1/") && !strings.HasPrefix(path, "/api/v1/terminal/")
}

// localTokenSession resolves a local-token request to an administrator
// session; ok is false when the request does not carry a valid local token
// from a local caller on a route the token covers.
//
// The session is a machine credential: the token file is readable by any
// process of the desktop user, so the guard against unattended callers
// growing the group graph (guard.go) applies to it as to an API key.
func (s *Server) localTokenSession(request *http.Request) (auth.Session, bool) {
	if s.clientToken == "" || !localTokenRoute(request.URL.Path) || !localCaller(request) {
		return auth.Session{}, false
	}
	token := bearerToken(request)
	if token == "" || subtle.ConstantTimeCompare([]byte(token), []byte(s.clientToken)) != 1 {
		return auth.Session{}, false
	}
	return auth.Session{Username: "local", MachineCredential: true}, true
}

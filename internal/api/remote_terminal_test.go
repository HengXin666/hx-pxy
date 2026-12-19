package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

const (
	remoteSessionToken = "remote-session-token"
	remoteSessionCSRF  = "remote-session-csrf"
	remoteGoodCode     = "123456"
)

// terminalDouble is a remote hx-pxyd's auth, terminal and update routes: the
// 2FA session route takes the API key and a code, terminal routes take only
// the session it opened, and an update moves the version.
type terminalDouble struct {
	mu      sync.Mutex
	seen    map[string][]http.Header
	expired bool
	version string
}

func (d *terminalDouble) headers(path string) []http.Header {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.seen[path]
}

func (d *terminalDouble) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	d.mu.Lock()
	if d.seen == nil {
		d.seen = map[string][]http.Header{}
	}
	d.seen[request.URL.Path] = append(d.seen[request.URL.Path], request.Header.Clone())
	expired, version := d.expired, d.version
	d.mu.Unlock()
	keyed := request.Header.Get("Authorization") == "Bearer "+remoteTestKey
	session := !expired && request.Header.Get("Cookie") == sessionCookieName+"="+remoteSessionToken
	switch path := request.URL.Path; {
	case path == "/api/v1/system/info":
		writeJSON(writer, http.StatusOK, map[string]any{"version": version, "profile": "server"})
	case path == "/api/v1/auth/2fa/session" && keyed:
		var body struct{ Code string }
		_ = json.NewDecoder(request.Body).Decode(&body)
		if body.Code != remoteGoodCode {
			writeJSON(writer, http.StatusUnprocessableEntity, map[string]any{"error": map[string]string{"code": "invalid_two_factor_code"}})
			return
		}
		writeJSON(writer, http.StatusCreated, twoFactorSessionResponse{Token: remoteSessionToken, CSRFToken: remoteSessionCSRF, ExpiresAt: time.Now().Add(time.Hour)})
	case path == "/api/v1/auth/logout":
		writer.WriteHeader(http.StatusNoContent)
	case path == "/api/v1/system/update" && keyed && request.Method == http.MethodPost:
		d.mu.Lock()
		d.version = "2.0.0"
		d.mu.Unlock()
		writeJSON(writer, http.StatusAccepted, map[string]bool{"accepted": true})
	case strings.HasPrefix(path, "/api/v1/terminal/") && !session:
		writer.Header().Set("Set-Cookie", sessionCookieName+"=remote")
		writeJSON(writer, http.StatusUnauthorized, map[string]any{"error": map[string]string{"code": "unauthenticated"}})
	case path == "/api/v1/terminal/status":
		writeJSON(writer, http.StatusOK, map[string]any{"enabled": true, "two_factor_verified": true})
	case path == "/api/v1/terminal/files/mkdir":
		writeJSON(writer, http.StatusOK, map[string]any{"csrf": request.Header.Get("X-CSRF-Token")})
	case path == "/api/v1/terminal/ws":
		connection, err := websocket.Accept(writer, request, nil)
		if err != nil {
			return
		}
		defer connection.CloseNow()
		for {
			kind, payload, err := connection.Read(request.Context())
			if err != nil {
				return
			}
			if err := connection.Write(request.Context(), kind, append([]byte("echo:"), payload...)); err != nil {
				return
			}
		}
	default:
		http.NotFound(writer, request)
	}
}

func openRemoteSession(t *testing.T, h remoteHarness) {
	t.Helper()
	opened := doJSON(t, http.MethodPost, h.local.URL+RemotesPrefix+h.id+"/terminal/session", `{"code":"`+remoteGoodCode+`"}`, http.StatusOK)
	if opened["status"] != "verified" {
		t.Fatalf("open session = %v", opened)
	}
}

func bodyErrorCode(body map[string]any) string {
	if inner, ok := body["error"].(map[string]any); ok {
		code, _ := inner["code"].(string)
		return code
	}
	return ""
}

func TestRemoteTerminalTakesTheRemotesTwoFactor(t *testing.T) {
	double := &terminalDouble{version: "1.9.0"}
	h := newRemoteHarnessFor(t, double, 0)
	base := h.local.URL + RemotesPrefix + h.id

	needs := doJSON(t, http.MethodGet, base+"/api/terminal/status", "", http.StatusForbidden)
	if bodyErrorCode(needs) != "remote_terminal_requires_two_factor_verification" || len(double.headers("/api/v1/terminal/status")) != 0 {
		t.Fatalf("terminal before 2FA = %v, remote saw %d", needs, len(double.headers("/api/v1/terminal/status")))
	}
	wrong := doJSON(t, http.MethodPost, base+"/terminal/session", `{"code":"000000"}`, http.StatusUnprocessableEntity)
	if bodyErrorCode(wrong) != "invalid_two_factor_code" {
		t.Fatalf("wrong code = %v", wrong)
	}
	opened := doJSON(t, http.MethodPost, base+"/terminal/session", `{"code":"`+remoteGoodCode+`"}`, http.StatusOK)
	if raw, _ := json.Marshal(opened); strings.Contains(string(raw), remoteSessionToken) || strings.Contains(string(raw), remoteSessionCSRF) {
		t.Fatalf("the remote session reached the client: %s", raw)
	}

	status := doJSON(t, http.MethodGet, base+"/api/terminal/status", "", http.StatusOK)
	if status["two_factor_verified"] != true {
		t.Fatalf("status = %v", status)
	}
	mkdir := doJSON(t, http.MethodPost, base+"/api/terminal/files/mkdir", `{}`, http.StatusOK)
	if mkdir["csrf"] != remoteSessionCSRF {
		t.Fatalf("terminal write carried CSRF %v, want the remote session's", mkdir["csrf"])
	}
	for _, header := range double.headers("/api/v1/terminal/status") {
		if header.Get("Authorization") != "" || header.Get("Cookie") != sessionCookieName+"="+remoteSessionToken {
			t.Fatalf("terminal route got Authorization %q Cookie %q", header.Get("Authorization"), header.Get("Cookie"))
		}
	}
	for _, header := range double.headers("/api/v1/auth/2fa/session") {
		if header.Get("Cookie") != "" || header.Get("X-CSRF-Token") != "" {
			t.Fatalf("local credentials reached the remote: %v", header)
		}
	}

	// The remote ends the session: the next terminal call asks for a code and
	// the daemon stops presenting the dead session.
	double.mu.Lock()
	double.expired = true
	double.mu.Unlock()
	lapsed := doJSON(t, http.MethodGet, base+"/api/terminal/status", "", http.StatusForbidden)
	if bodyErrorCode(lapsed) != "remote_terminal_requires_two_factor_verification" {
		t.Fatalf("lapsed = %v", lapsed)
	}
	seen := len(double.headers("/api/v1/terminal/status"))
	doJSON(t, http.MethodGet, base+"/api/terminal/status", "", http.StatusForbidden)
	if len(double.headers("/api/v1/terminal/status")) != seen {
		t.Fatal("the dropped session was presented again")
	}

	double.mu.Lock()
	double.expired = false
	double.mu.Unlock()
	openRemoteSession(t, h)
	request, _ := http.NewRequest(http.MethodDelete, base+"/terminal/session", nil)
	response, err := http.DefaultClient.Do(request)
	if err != nil || response.StatusCode != http.StatusNoContent {
		t.Fatalf("DELETE session = %v %v", response, err)
	}
	if logouts := double.headers("/api/v1/auth/logout"); len(logouts) == 0 || logouts[len(logouts)-1].Get("X-CSRF-Token") != remoteSessionCSRF {
		t.Fatalf("forgetting the session did not log it out on the remote: %v", logouts)
	}
	doJSON(t, http.MethodGet, base+"/api/terminal/status", "", http.StatusForbidden)
	if strings.Contains(h.logs.String(), remoteSessionToken) || strings.Contains(h.logs.String(), remoteTestKey) {
		t.Fatal("a remote credential reached the log")
	}
}

func dialRemote(t *testing.T, h remoteHarness, path string, header http.Header) (*websocket.Conn, *http.Response, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	url := "ws" + strings.TrimPrefix(h.local.URL, "http") + RemotesPrefix + h.id + path
	return websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader: header})
}

func TestRemoteTerminalWebSocketPassthrough(t *testing.T) {
	double := &terminalDouble{version: "1.9.0"}
	// A short ReadTimeout and passthrough timeout prove an open terminal
	// outlives both.
	h := newRemoteHarnessFor(t, double, 300*time.Millisecond)
	saved := remoteTimeout
	remoteTimeout = 300 * time.Millisecond
	t.Cleanup(func() { remoteTimeout = saved })
	local := http.Header{"Cookie": {sessionCookieName + "=local"}, "Authorization": {"Bearer local-token"}, "X-Csrf-Token": {"local-csrf"}}

	if _, response, err := dialRemote(t, h, "/api/terminal/ws", local); err == nil || response == nil || response.StatusCode != http.StatusForbidden {
		t.Fatalf("WebSocket before 2FA: response %v err %v, want 403", response, err)
	}
	openRemoteSession(t, h)
	if _, response, err := dialRemote(t, h, "/api/events", local); err == nil || response == nil || response.StatusCode != http.StatusNotImplemented {
		t.Fatalf("non-terminal WebSocket: response %v err %v, want 501", response, err)
	}
	if _, response, err := dialRemote(t, h, "/api/terminal/ws", http.Header{"Origin": {"https://evil.example"}}); err == nil || response == nil || response.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign origin: response %v err %v, want 403", response, err)
	}

	connection, _, err := dialRemote(t, h, "/api/terminal/ws", local)
	if err != nil {
		t.Fatal(err)
	}
	defer connection.CloseNow()
	roundTrip := func(text string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := connection.Write(ctx, websocket.MessageText, []byte(text)); err != nil {
			t.Fatal(err)
		}
		kind, payload, err := connection.Read(ctx)
		if err != nil || kind != websocket.MessageText || string(payload) != "echo:"+text {
			t.Fatalf("read = %v %q %v", kind, payload, err)
		}
	}
	roundTrip(`{"type":"input","data":"ls\r"}`)
	time.Sleep(700 * time.Millisecond)
	roundTrip(`{"type":"ping"}`)

	sockets := double.headers("/api/v1/terminal/ws")
	last := sockets[len(sockets)-1]
	if last.Get("Cookie") != sessionCookieName+"="+remoteSessionToken || last.Get("Authorization") != "" || last.Get("X-Csrf-Token") != "" {
		t.Fatalf("remote WebSocket headers = %v", last)
	}
	_ = connection.Close(websocket.StatusNormalClosure, "bye")

	// A lapsed session on the WebSocket asks for a new code and is dropped.
	double.mu.Lock()
	double.expired = true
	double.mu.Unlock()
	if _, response, err := dialRemote(t, h, "/api/terminal/ws", nil); err == nil || response == nil || response.StatusCode != http.StatusForbidden {
		t.Fatalf("lapsed WebSocket: response %v err %v, want 403", response, err)
	}
	double.mu.Lock()
	double.expired = false
	double.mu.Unlock()
	seen := len(double.headers("/api/v1/terminal/ws"))
	if _, response, err := dialRemote(t, h, "/api/terminal/ws", nil); err == nil || response == nil || response.StatusCode != http.StatusForbidden ||
		len(double.headers("/api/v1/terminal/ws")) != seen {
		t.Fatalf("after a lapse the dropped session was presented again: response %v err %v", response, err)
	}
}

func TestRemoteUpdateThroughPassthrough(t *testing.T) {
	double := &terminalDouble{version: "1.9.0"}
	h := newRemoteHarnessFor(t, double, 0)
	base := h.local.URL + RemotesPrefix + h.id + "/api/"
	if before := doJSON(t, http.MethodGet, base+"system/info", "", http.StatusOK); before["version"] != "1.9.0" {
		t.Fatalf("before = %v", before)
	}
	if accepted := doJSON(t, http.MethodPost, base+"system/update", "", http.StatusAccepted); accepted["accepted"] != true {
		t.Fatalf("update = %v", accepted)
	}
	if after := doJSON(t, http.MethodGet, base+"system/info", "", http.StatusOK); after["version"] != "2.0.0" {
		t.Fatalf("after = %v", after)
	}
	updates := double.headers("/api/v1/system/update")
	if len(updates) != 1 || updates[0].Get("Authorization") != "Bearer "+remoteTestKey || updates[0].Get("Cookie") != "" {
		t.Fatalf("update reached the remote with %v", updates)
	}
}

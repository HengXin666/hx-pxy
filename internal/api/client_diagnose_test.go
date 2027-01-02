package api

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
	"github.com/HengXin666/hx-pxy/internal/switchclose"
)

func TestClientCloseOnSwitchSwitch(t *testing.T) {
	server, _ := newClientTestServer(t)
	handler := server.Handler()
	var status clientprofile.Status
	got := clientRequest(t, handler, http.MethodGet, "/api/v1/client/status", "", nil)
	if err := json.Unmarshal(got.Body.Bytes(), &status); err != nil || !status.CloseOnSwitch {
		t.Fatalf("default status = %s, %v; closeOnSwitch defaults to true", got.Body.String(), err)
	}
	got = clientRequest(t, handler, http.MethodPut, "/api/v1/client/close-on-switch", `{"enabled":false}`,
		map[string]string{"Content-Type": "application/json", "If-Match": "0"})
	if got.Code != http.StatusOK {
		t.Fatalf("PUT close-on-switch: %d %s", got.Code, got.Body.String())
	}
	if err := json.Unmarshal(got.Body.Bytes(), &status); err != nil || status.CloseOnSwitch || status.Revision != 1 {
		t.Fatalf("after PUT: %s, %v", got.Body.String(), err)
	}
	got = clientRequest(t, handler, http.MethodPut, "/api/v1/client/close-on-switch", `{"enabled":true}`,
		map[string]string{"Content-Type": "application/json", "If-Match": "0"})
	if got.Code != http.StatusConflict || clientErrorCode(t, got) != "revision_conflict" {
		t.Fatalf("stale If-Match: %d %s", got.Code, got.Body.String())
	}
}

func TestClientSwitchCloseMode(t *testing.T) {
	server, _ := newClientTestServer(t)
	handler := server.Handler()
	var status clientprofile.Status
	got := clientRequest(t, handler, http.MethodGet, "/api/v1/client/status", "", nil)
	if err := json.Unmarshal(got.Body.Bytes(), &status); err != nil || status.SwitchClose != switchclose.ModeSmart {
		t.Fatalf("default status = %s, %v; switchClose defaults to smart", got.Body.String(), err)
	}
	got = clientRequest(t, handler, http.MethodPut, "/api/v1/client/close-on-switch", `{"mode":"all"}`,
		map[string]string{"Content-Type": "application/json"})
	if err := json.Unmarshal(got.Body.Bytes(), &status); got.Code != http.StatusOK || err != nil || status.SwitchClose != switchclose.ModeAll || !status.CloseOnSwitch {
		t.Fatalf("PUT mode all: %d %s", got.Code, got.Body.String())
	}
	for _, body := range []string{`{"mode":"affected"}`, `{}`} {
		got = clientRequest(t, handler, http.MethodPut, "/api/v1/client/close-on-switch", body,
			map[string]string{"Content-Type": "application/json"})
		if got.Code != http.StatusBadRequest || clientErrorCode(t, got) != "invalid_request" {
			t.Fatalf("PUT %s: %d %s", body, got.Code, got.Body.String())
		}
	}
}

func TestClientDiagnoseRejectsBadURL(t *testing.T) {
	server, _ := newClientTestServer(t)
	got := clientRequest(t, server.Handler(), http.MethodPost, "/api/v1/client/diagnose", `{"url":"ftp://example.com"}`,
		map[string]string{"Content-Type": "application/json"})
	if got.Code != http.StatusBadRequest || clientErrorCode(t, got) != "invalid_request" {
		t.Fatalf("ftp url: %d %s", got.Code, got.Body.String())
	}
}

package api

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestClientStrictModeRoute(t *testing.T) {
	server, _ := newClientTestServer(t)
	handler := server.Handler()
	recorder := clientRequest(t, handler, http.MethodPut, "/api/v1/client/strict-mode", `{"enabled":true}`, nil)
	if recorder.Code != http.StatusOK {
		t.Fatalf("PUT strict-mode = %d %s", recorder.Code, recorder.Body.String())
	}
	var status struct {
		StrictMode struct {
			Enabled bool   `json:"enabled"`
			IPv6    string `json:"ipv6"`
		} `json:"strictMode"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &status); err != nil || !status.StrictMode.Enabled || status.StrictMode.IPv6 != "block" {
		t.Fatalf("status strictMode = %+v (%v)", status.StrictMode, err)
	}
	recorder = clientRequest(t, handler, http.MethodPut, "/api/v1/client/strict-mode", `{"enabled":true,"ipv6":"maybe"}`, nil)
	if recorder.Code != http.StatusBadRequest || clientErrorCode(t, recorder) != "invalid_request" {
		t.Fatalf("PUT invalid strict-mode = %d %s", recorder.Code, recorder.Body.String())
	}
}

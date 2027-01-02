package api

import (
	"net/http"
	"testing"
)

func TestClientAPIMultiSpeedTestRejectsBadRequests(t *testing.T) {
	server, _ := newClientTestServer(t)
	handler := server.Handler()
	for _, path := range []string{
		"/api/v1/client/speedtest/multi",
		"/api/v1/client/speedtest/multi?proxy=x&dest=nope",
		"/api/v1/client/speedtest/multi?proxy=x&url=ftp://x/f",
	} {
		got := clientRequest(t, handler, http.MethodGet, path, "", nil)
		if got.Code != http.StatusBadRequest || clientErrorCode(t, got) != "invalid_request" {
			t.Fatalf("%s: %d %s", path, got.Code, got.Body)
		}
	}
	if got := splitList(" "); got != nil {
		t.Fatalf("empty list = %v", got)
	}
}

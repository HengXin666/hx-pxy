package api

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

func TestClientBlockPCDNSwitch(t *testing.T) {
	server, _ := newClientTestServer(t)
	handler := server.Handler()
	var status clientprofile.Status
	got := clientRequest(t, handler, http.MethodGet, "/api/v1/client/status", "", nil)
	if err := json.Unmarshal(got.Body.Bytes(), &status); err != nil || !status.BlockPCDN {
		t.Fatalf("default status = %s, %v; blockPCDN defaults to true", got.Body.String(), err)
	}
	got = clientRequest(t, handler, http.MethodPut, "/api/v1/client/block-pcdn", `{"enabled":false}`,
		map[string]string{"Content-Type": "application/json", "If-Match": "0"})
	if got.Code != http.StatusOK {
		t.Fatalf("PUT block-pcdn: %d %s", got.Code, got.Body.String())
	}
	if err := json.Unmarshal(got.Body.Bytes(), &status); err != nil || status.BlockPCDN || status.Revision != 1 {
		t.Fatalf("after PUT: %s, %v", got.Body.String(), err)
	}
	got = clientRequest(t, handler, http.MethodPut, "/api/v1/client/block-pcdn", `{"enabled":true}`,
		map[string]string{"Content-Type": "application/json", "If-Match": "0"})
	if got.Code != http.StatusConflict || clientErrorCode(t, got) != "revision_conflict" {
		t.Fatalf("stale If-Match: %d %s", got.Code, got.Body.String())
	}
}

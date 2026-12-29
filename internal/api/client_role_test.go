package api

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

func TestClientRoleSwitch(t *testing.T) {
	server, _ := newClientTestServer(t)
	handler := server.Handler()
	headers := map[string]string{"Content-Type": "application/json"}
	put := func(path, body string) (int, clientprofile.Status, string) {
		t.Helper()
		got := clientRequest(t, handler, http.MethodPut, path, body, headers)
		var status clientprofile.Status
		if got.Code == http.StatusOK {
			if err := json.Unmarshal(got.Body.Bytes(), &status); err != nil {
				t.Fatal(err)
			}
			return got.Code, status, ""
		}
		return got.Code, status, clientErrorCode(t, got)
	}
	code, status, _ := put("/api/v1/client/role", `{"role":"service"}`)
	if code != http.StatusOK || status.Role.Current != clientprofile.RoleService || status.TUN.Enabled || status.Role.Summary == "" {
		t.Fatalf("PUT role service: %d %+v %+v", code, status.Role, status.TUN)
	}
	if code, _, errCode := put("/api/v1/client/tun", `{"enabled":true}`); code != http.StatusConflict || errCode != "service_role" {
		t.Fatalf("PUT tun in service role: %d %s", code, errCode)
	}
	// The test data plane reports a foreign TUN, which the desktop proxy
	// would fight over the default route: confirm first.
	if want := []string{clientprofile.TakeoverForeignTUN}; len(status.Role.Takeover) != 1 || status.Role.Takeover[0] != want[0] {
		t.Fatalf("takeover plan = %v, want %v", status.Role.Takeover, want)
	}
	if code, _, errCode := put("/api/v1/client/role", `{"role":"desktop"}`); code != http.StatusConflict || errCode != "confirmation_required" {
		t.Fatalf("PUT role desktop unconfirmed: %d %s", code, errCode)
	}
	code, status, _ = put("/api/v1/client/role", `{"role":"desktop","confirm":true}`)
	if code != http.StatusOK || status.Role.Current != clientprofile.RoleDesktop || len(status.Role.Takeover) != 0 {
		t.Fatalf("PUT role desktop confirmed: %d %+v", code, status.Role)
	}
	if code, _, errCode := put("/api/v1/client/role", `{"role":"proxy"}`); code != http.StatusBadRequest || errCode != "invalid_request" {
		t.Fatalf("PUT bad role: %d %s", code, errCode)
	}
}

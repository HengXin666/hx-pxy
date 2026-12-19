package api

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

func TestClientAPITUNBypass(t *testing.T) {
	server, _ := newClientTestServer(t)
	handler := server.Handler()
	put := clientRequest(t, handler, http.MethodPut, "/api/v1/client/tun-bypass",
		`{"domains":["WeType.Weixin.qq.com"],"cidrs":["203.0.113.7/24"],"uids":[1001]}`, nil)
	if put.Code != http.StatusOK {
		t.Fatalf("put: %d %s", put.Code, put.Body)
	}
	var status clientprofile.Status
	if err := json.Unmarshal(put.Body.Bytes(), &status); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(status.TUNBypass.Domains, []string{"wetype.weixin.qq.com"}) ||
		!slices.Equal(status.TUNBypass.CIDRs, []string{"203.0.113.0/24"}) || !slices.Equal(status.TUNBypass.UIDs, []int{1001}) {
		t.Fatalf("status bypass = %+v", status.TUNBypass)
	}
	got := clientRequest(t, handler, http.MethodGet, "/api/v1/client/status", "", nil)
	var again clientprofile.Status
	if err := json.Unmarshal(got.Body.Bytes(), &again); err != nil || !slices.Equal(again.TUNBypass.Domains, status.TUNBypass.Domains) {
		t.Fatalf("GET /status bypass = %+v, %v", again.TUNBypass, err)
	}
	if bad := clientRequest(t, handler, http.MethodPut, "/api/v1/client/tun-bypass", `{"domains":["a.com,DIRECT"]}`, nil); bad.Code != http.StatusBadRequest {
		t.Fatalf("invalid domain: %d %s", bad.Code, bad.Body)
	}
	if stale := clientRequest(t, handler, http.MethodPut, "/api/v1/client/tun-bypass", `{}`, map[string]string{"If-Match": "999"}); stale.Code != http.StatusConflict {
		t.Fatalf("stale If-Match: %d", stale.Code)
	}
}

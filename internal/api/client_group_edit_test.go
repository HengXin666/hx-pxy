package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

func TestClientAPIGroupHideAndDelete(t *testing.T) {
	server, _ := newClientTestServer(t)
	handler := server.Handler()
	content := `proxy-groups:\n  - {name: 节点选择, type: select, proxies: [DIRECT]}\n  - {name: 多余, type: select, proxies: [DIRECT]}\nrules:\n  - MATCH,节点选择\n`
	created := clientRequest(t, handler, http.MethodPost, "/api/v1/client/profiles", `{"name":"g","type":"local","content":"`+content+`"}`, nil)
	var view clientprofile.ProfileView
	_ = json.Unmarshal(created.Body.Bytes(), &view)
	if got := clientRequest(t, handler, http.MethodPut, "/api/v1/client/profiles/active", `{"id":"`+view.ID+`"}`, nil); got.Code != http.StatusOK {
		t.Fatalf("activate: %d %s", got.Code, got.Body)
	}

	// the test data plane always lists 节点选择
	hide := clientRequest(t, handler, http.MethodPut, "/api/v1/client/groups/"+"%E8%8A%82%E7%82%B9%E9%80%89%E6%8B%A9"+"/hidden", `{"hidden":true}`, nil)
	if hide.Code != http.StatusOK || !strings.Contains(hide.Body.String(), `"names":["节点选择"]`) {
		t.Fatalf("hide: %d %s", hide.Code, hide.Body)
	}
	listed := clientRequest(t, handler, http.MethodGet, "/api/v1/client/groups", "", nil)
	if !strings.Contains(listed.Body.String(), `"userHidden":true`) {
		t.Fatalf("groups: %s", listed.Body)
	}
	if got := clientRequest(t, handler, http.MethodGet, "/api/v1/client/groups/hidden", "", nil); !strings.Contains(got.Body.String(), view.ID) {
		t.Fatalf("hidden list: %s", got.Body)
	}

	refused := clientRequest(t, handler, http.MethodDelete, "/api/v1/client/groups/%E8%8A%82%E7%82%B9%E9%80%89%E6%8B%A9", "", nil)
	var body struct {
		Error struct {
			Code       string                         `json:"code"`
			References []clientprofile.GroupReference `json:"references"`
			Total      int                            `json:"total"`
		} `json:"error"`
	}
	_ = json.Unmarshal(refused.Body.Bytes(), &body)
	if refused.Code != http.StatusConflict || body.Error.Code != "group_referenced" || body.Error.Total != 1 ||
		body.Error.References[0] != (clientprofile.GroupReference{Kind: "rule", Name: "MATCH,节点选择"}) {
		t.Fatalf("referenced delete: %d %s", refused.Code, refused.Body)
	}
	deleted := clientRequest(t, handler, http.MethodDelete, "/api/v1/client/groups/%E5%A4%9A%E4%BD%99", "", nil)
	if deleted.Code != http.StatusOK || !strings.Contains(deleted.Body.String(), `"kind":"groups"`) {
		t.Fatalf("delete: %d %s", deleted.Code, deleted.Body)
	}
	layer := clientRequest(t, handler, http.MethodGet, "/api/v1/client/enhancements/"+view.ID+"/groups", "", nil)
	if !strings.Contains(layer.Body.String(), "- 多余") {
		t.Fatalf("layer: %s", layer.Body)
	}
	if stale := clientRequest(t, handler, http.MethodDelete, "/api/v1/client/groups/x", "", map[string]string{"If-Match": "1"}); stale.Code != http.StatusConflict ||
		clientErrorCode(t, stale) != "revision_conflict" {
		t.Fatalf("stale delete: %d %s", stale.Code, stale.Body)
	}
}

package api

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

func TestClientAPITopologyRetargetAndNodeGroups(t *testing.T) {
	server, _ := newClientTestServer(t)
	handler := server.Handler()
	content := `proxies:\n  - {name: us1, type: socks5, server: 127.0.0.1, port: 1}\n  - {name: us2, type: socks5, server: 127.0.0.1, port: 2}\nproxy-groups:\n  - {name: 节点选择, type: select, proxies: [us1, DIRECT]}\nrules:\n  - DOMAIN-SUFFIX,openai.com,节点选择\n  - GEOIP,CN,DIRECT\n  - MATCH,节点选择\n`
	created := clientRequest(t, handler, http.MethodPost, "/api/v1/client/profiles", `{"name":"t","type":"local","content":"`+content+`"}`, nil)
	var view clientprofile.ProfileView
	_ = json.Unmarshal(created.Body.Bytes(), &view)
	if got := clientRequest(t, handler, http.MethodPut, "/api/v1/client/profiles/active", `{"id":"`+view.ID+`"}`, nil); got.Code != http.StatusOK {
		t.Fatalf("activate: %d %s", got.Code, got.Body)
	}

	listed := clientRequest(t, handler, http.MethodGet, "/api/v1/client/topology?kind=direct", "", nil)
	var topology clientprofile.Topology
	_ = json.Unmarshal(listed.Body.Bytes(), &topology)
	if listed.Code != http.StatusOK || topology.AllRules != 3 || topology.Total != 1 || topology.Rules[0].Text != "GEOIP,CN,DIRECT" {
		t.Fatalf("topology: %d %s", listed.Code, listed.Body)
	}
	if bad := clientRequest(t, handler, http.MethodGet, "/api/v1/client/topology?limit=x", "", nil); bad.Code != http.StatusBadRequest {
		t.Fatalf("bad limit: %d", bad.Code)
	}

	put := clientRequest(t, handler, http.MethodPut, "/api/v1/client/node-groups/"+url.PathEscape("我的美国"), `{"type":"fallback","proxies":["us1","us2"]}`, nil)
	if put.Code != http.StatusOK || !strings.Contains(put.Body.String(), `"interval":300`) {
		t.Fatalf("put node group: %d %s", put.Code, put.Body)
	}
	if conflict := clientRequest(t, handler, http.MethodPut, "/api/v1/client/node-groups/"+url.PathEscape("节点选择"), `{"type":"select","proxies":["us1"]}`, nil); conflict.Code != http.StatusUnprocessableEntity || clientErrorCode(t, conflict) != "name_conflict" {
		t.Fatalf("name conflict: %d %s", conflict.Code, conflict.Body)
	}
	if mismatch := clientRequest(t, handler, http.MethodPut, "/api/v1/client/node-groups/a", `{"name":"b","type":"select","proxies":["us1"]}`, nil); mismatch.Code != http.StatusBadRequest {
		t.Fatalf("name mismatch: %d", mismatch.Code)
	}
	if groups := clientRequest(t, handler, http.MethodGet, "/api/v1/client/node-groups", "", nil); !strings.Contains(groups.Body.String(), `"name":"我的美国"`) {
		t.Fatalf("node groups: %s", groups.Body)
	}

	retarget := clientRequest(t, handler, http.MethodPut, "/api/v1/client/topology/rules/target", `{"rule":"DOMAIN-SUFFIX,openai.com,节点选择","target":"我的美国"}`, nil)
	if retarget.Code != http.StatusOK || !strings.Contains(retarget.Body.String(), `"rule":"DOMAIN-SUFFIX,openai.com,我的美国"`) {
		t.Fatalf("retarget: %d %s", retarget.Code, retarget.Body)
	}
	if missing := clientRequest(t, handler, http.MethodPut, "/api/v1/client/topology/rules/target", `{"rule":"DOMAIN,x.example,DIRECT","target":"DIRECT"}`, nil); missing.Code != http.StatusNotFound {
		t.Fatalf("unknown rule: %d %s", missing.Code, missing.Body)
	}
	if refused := clientRequest(t, handler, http.MethodDelete, "/api/v1/client/node-groups/"+url.PathEscape("我的美国"), "", nil); refused.Code != http.StatusConflict || clientErrorCode(t, refused) != "group_referenced" {
		t.Fatalf("referenced delete: %d %s", refused.Code, refused.Body)
	}
	clientRequest(t, handler, http.MethodPut, "/api/v1/client/topology/rules/target", `{"rule":"DOMAIN-SUFFIX,openai.com,我的美国","target":""}`, nil)
	if deleted := clientRequest(t, handler, http.MethodDelete, "/api/v1/client/node-groups/"+url.PathEscape("我的美国"), "", nil); deleted.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", deleted.Code, deleted.Body)
	}
}

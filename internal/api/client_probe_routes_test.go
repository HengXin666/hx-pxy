package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

func TestClientAPIRuleGroupsAndProviders(t *testing.T) {
	server, _ := newClientTestServer(t)
	handler := server.Handler()
	got := clientRequest(t, handler, http.MethodGet, "/api/v1/client/rules/groups?by=segment", "", nil)
	if got.Code != http.StatusOK {
		t.Fatalf("groups: %d %s", got.Code, got.Body)
	}
	var groups clientprofile.RuleGroups
	if err := json.Unmarshal(got.Body.Bytes(), &groups); err != nil {
		t.Fatal(err)
	}
	if groups.Total != 3 || len(groups.Groups) != 2 || groups.Groups[0].Total != 2 || groups.Groups[1].Coverage != 1200 {
		t.Fatalf("groups = %+v", groups)
	}
	if bad := clientRequest(t, handler, http.MethodGet, "/api/v1/client/rules/groups?by=nope", "", nil); bad.Code != http.StatusBadRequest {
		t.Fatalf("bad by: %d", bad.Code)
	}
	providers := clientRequest(t, handler, http.MethodGet, "/api/v1/client/rule-providers", "", nil)
	if providers.Code != http.StatusOK {
		t.Fatalf("providers: %d", providers.Code)
	}
	refresh := clientRequest(t, handler, http.MethodPost, "/api/v1/client/rule-providers/proxy/refresh", "", nil)
	if refresh.Code != http.StatusOK {
		t.Fatalf("refresh: %d %s", refresh.Code, refresh.Body)
	}
	missing := clientRequest(t, handler, http.MethodPost, "/api/v1/client/rule-providers/none/refresh", "", nil)
	if missing.Code != http.StatusNotFound {
		t.Fatalf("refresh missing: %d", missing.Code)
	}
}

func TestClientAPIBestAndSpeedTestErrors(t *testing.T) {
	server, _ := newClientTestServer(t)
	handler := server.Handler()
	best := clientRequest(t, handler, http.MethodPost, "/api/v1/client/groups/"+"%E8%8A%82%E7%82%B9%E9%80%89%E6%8B%A9"+"/best", `{}`, nil)
	if best.Code != http.StatusOK {
		t.Fatalf("best: %d %s", best.Code, best.Body)
	}
	var result clientprofile.BestResult
	if err := json.Unmarshal(best.Body.Bytes(), &result); err != nil || result.Group != "节点选择" {
		t.Fatalf("best = %+v, %v", result, err)
	}
	noProxy := clientRequest(t, handler, http.MethodGet, "/api/v1/client/speedtest", "", nil)
	if noProxy.Code != http.StatusBadRequest || clientErrorCode(t, noProxy) != "invalid_request" {
		t.Fatalf("speedtest without proxy: %d %s", noProxy.Code, noProxy.Body)
	}
}

func TestClientAPITrafficPoll(t *testing.T) {
	server, _ := newClientTestServer(t)
	got := clientRequest(t, server.Handler(), http.MethodGet, "/api/v1/client/traffic", "", nil)
	if got.Code != http.StatusOK {
		t.Fatalf("traffic: %d %s", got.Code, got.Body)
	}
	var traffic clientprofile.Traffic
	if err := json.Unmarshal(got.Body.Bytes(), &traffic); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{`"direct":{`, `"proxy":{`, `"reject":{`, `"top":[]`} {
		if !strings.Contains(got.Body.String(), field) {
			t.Fatalf("traffic lacks %s: %s", field, got.Body)
		}
	}
}

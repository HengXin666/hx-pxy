package api

import (
	"net/http"
	"strings"
	"testing"
)

func TestClientAPIGroupSummaryAndMemberPages(t *testing.T) {
	server, _ := newClientTestServer(t)
	handler := server.Handler()

	full := clientRequest(t, handler, http.MethodGet, "/api/v1/client/groups", "", nil)
	if full.Code != http.StatusOK || !strings.Contains(full.Body.String(), `"all":[]`) {
		t.Fatalf("full: %d %s", full.Code, full.Body)
	}
	summary := clientRequest(t, handler, http.MethodGet, "/api/v1/client/groups?view=summary", "", nil)
	if body := summary.Body.String(); summary.Code != http.StatusOK || !strings.Contains(body, `"size":0`) || strings.Contains(body, `"all"`) {
		t.Fatalf("summary: %d %s", summary.Code, body)
	}
	if bad := clientRequest(t, handler, http.MethodGet, "/api/v1/client/groups?view=tree", "", nil); bad.Code != http.StatusBadRequest {
		t.Fatalf("bad view: %d", bad.Code)
	}

	// the test data plane lists 节点选择 with no members
	page := clientRequest(t, handler, http.MethodGet, "/api/v1/client/groups/%E8%8A%82%E7%82%B9%E9%80%89%E6%8B%A9/members?limit=50&q=hk", "", nil)
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), `"items":[],"total":0,"offset":0,"limit":50`) {
		t.Fatalf("members: %d %s", page.Code, page.Body)
	}
	if missing := clientRequest(t, handler, http.MethodGet, "/api/v1/client/groups/nope/members", "", nil); missing.Code != http.StatusNotFound {
		t.Fatalf("unknown group: %d", missing.Code)
	}
	if bad := clientRequest(t, handler, http.MethodGet, "/api/v1/client/groups/x/members?state=slow", "", nil); bad.Code != http.StatusBadRequest {
		t.Fatalf("bad state: %d", bad.Code)
	}
	if bad := clientRequest(t, handler, http.MethodGet, "/api/v1/client/events?topics=groups.summary,nope", "", nil); bad.Code != http.StatusBadRequest {
		t.Fatalf("unknown topic beside groups.summary: %d", bad.Code)
	}
}

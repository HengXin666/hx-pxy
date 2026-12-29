package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/envrepair"
)

// fakeEnvFixDaemon answers system/info and /client/envfix; it records the
// ids posted to apply and the undone backup.
func fakeEnvFixDaemon(t *testing.T, applied *[]string, undone *string) *httptest.Server {
	t.Helper()
	token := strings.Repeat("cd", 32)
	tokenFile := filepath.Join(t.TempDir(), "client-token")
	if err := os.WriteFile(tokenFile, []byte(token), 0o600); err != nil {
		t.Fatal(err)
	}
	plan := envrepair.Plan{Actions: []envrepair.Action{
		{ID: "ip_rule:inet:9100:ab", Privilege: envrepair.PrivilegeNetAdmin, Summary: "hx-pxy 留下的 ip rule"},
		{ID: "ip_rule:inet:9000:cd", Privilege: envrepair.PrivilegeReport, Summary: "Clash 的 ip rule, 只报告"},
		{ID: "resolv_conf:198.18.0.2", Privilege: envrepair.PrivilegeRoot, Summary: "假 IP DNS", Manual: "sudo sed ..."},
	}}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path == "/api/v1/system/info" {
			_ = json.NewEncoder(writer).Encode(map[string]any{"features": []string{"client"}, "client_token_file": tokenFile})
			return
		}
		if request.Header.Get("Authorization") != "Bearer "+token {
			writer.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch request.Method + " " + request.URL.Path {
		case "GET /api/v1/client/envfix":
			_ = json.NewEncoder(writer).Encode(plan)
		case "POST /api/v1/client/envfix/apply":
			var body struct {
				IDs []string `json:"ids"`
			}
			_ = json.NewDecoder(request.Body).Decode(&body)
			*applied = body.IDs
			_ = json.NewEncoder(writer).Encode(envrepair.ApplyResult{BackupID: "b1",
				Results: []envrepair.Result{{ID: body.IDs[0], Status: envrepair.StatusDone}}})
		case "POST /api/v1/client/envfix/backups/b1/undo":
			*undone = "b1"
			_ = json.NewEncoder(writer).Encode(envrepair.Backup{ID: "b1"})
		default:
			http.NotFound(writer, request)
		}
	}))
	t.Cleanup(server.Close)
	t.Setenv("HX_PXY_CLIENT_TOKEN_FILE", "")
	return server
}

func TestRunEnvFixPreviewChangesNothing(t *testing.T) {
	var applied []string
	var undone string
	server := fakeEnvFixDaemon(t, &applied, &undone)
	var out, errs bytes.Buffer
	if err := runEnvFix([]string{"--api", server.URL}, &out, &errs); err != nil {
		t.Fatalf("preview: %v (%s)", err, errs.String())
	}
	for _, want := range []string{"ip_rule:inet:9100:ab", "可修复 (路由)", "只报告", "手动: sudo sed ...", "什么都没改"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("output lacks %q:\n%s", want, out.String())
		}
	}
	if applied != nil {
		t.Fatalf("preview applied %v", applied)
	}
}

func TestRunEnvFixApplyAllRunsOnlyExecutableThenUndo(t *testing.T) {
	var applied []string
	var undone string
	server := fakeEnvFixDaemon(t, &applied, &undone)
	var out, errs bytes.Buffer
	if err := runEnvFix([]string{"--api", server.URL, "--apply-all"}, &out, &errs); err != nil {
		t.Fatalf("apply: %v (%s)", err, errs.String())
	}
	if !slices.Equal(applied, []string{"ip_rule:inet:9100:ab"}) {
		t.Fatalf("report and root actions must not be sent: %v", applied)
	}
	if !strings.Contains(out.String(), "hx-pxyd envfix --undo b1") {
		t.Fatalf("output lacks the undo hint:\n%s", out.String())
	}
	if err := runEnvFix([]string{"--api", server.URL, "--undo", "b1"}, &out, &errs); err != nil || undone != "b1" {
		t.Fatalf("undo: %v %q", err, undone)
	}
}

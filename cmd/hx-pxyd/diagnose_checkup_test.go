package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/checkup"
)

func TestRunDiagnoseWithoutURLRunsTheCheckup(t *testing.T) {
	token := strings.Repeat("cd", 32)
	tokenFile := filepath.Join(t.TempDir(), "client-token")
	if err := os.WriteFile(tokenFile, []byte(token), 0o600); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/api/v1/system/info":
			_ = json.NewEncoder(writer).Encode(map[string]any{"features": []string{"client"}, "client_token_file": tokenFile})
		case "/api/v1/client/checkup":
			if request.Method != http.MethodPost || request.Header.Get("Authorization") != "Bearer "+token {
				writer.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(writer).Encode(checkup.Report{Verdict: "fail", First: checkup.CheckSubscriptions,
				Summary: "订阅: 订阅刷新失败", DurationMs: 812, Checks: []checkup.Check{
					{ID: checkup.CheckDaemon, Title: "守护进程", Status: checkup.StatusPass, Detail: "hx-pxyd 0.3.19 在运行"},
					{ID: checkup.CheckSubscriptions, Title: "订阅", Status: checkup.StatusFail, Detail: "41 个监听器被扣下",
						Cause: "订阅刷新失败", Fix: "换新链接", Action: checkup.ActionRefreshSources, Repairable: true},
				}})
		default:
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()
	t.Setenv("HX_PXY_CLIENT_TOKEN_FILE", "")
	var out, errs bytes.Buffer
	if err := runDiagnose([]string{"--api", server.URL}, &out, &errs); err != nil {
		t.Fatalf("runDiagnose: %v (%s)", err, errs.String())
	}
	text := out.String()
	for _, want := range []string{"链路体检", "812 ms", "守护进程", "正常", "故障", "41 个监听器被扣下", "建议: 换新链接",
		"可一键修复: refresh_sources", "结论 fail: 订阅: 订阅刷新失败"} {
		if !strings.Contains(text, want) {
			t.Fatalf("output lacks %q:\n%s", want, text)
		}
	}
	out.Reset()
	if err := runDiagnose([]string{"--api", server.URL, "--json"}, &out, &errs); err != nil || !strings.Contains(out.String(), `"first": "subscriptions"`) {
		t.Fatalf("--json: %v\n%s", err, out.String())
	}
}

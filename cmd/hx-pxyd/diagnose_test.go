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

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

func TestRunDiagnosePrintsStagesAndVerdict(t *testing.T) {
	token := strings.Repeat("ab", 32)
	tokenFile := filepath.Join(t.TempDir(), "client-token")
	if err := os.WriteFile(tokenFile, []byte(token+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var asked string
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/api/v1/system/info":
			_ = json.NewEncoder(writer).Encode(map[string]any{"features": []string{"client"}, "client_token_file": tokenFile})
		case "/api/v1/client/diagnose":
			if request.Header.Get("Authorization") != "Bearer "+token {
				writer.WriteHeader(http.StatusUnauthorized)
				return
			}
			var body clientprofile.DiagnoseRequest
			_ = json.NewDecoder(request.Body).Decode(&body)
			asked = body.URL
			_ = json.NewEncoder(writer).Encode(clientprofile.DiagnoseResult{
				URL: body.URL, Rule: "MATCH", Chains: []string{"hk01", "节点选择"}, Node: "hk01",
				Stages: []clientprofile.Stage{
					{Name: clientprofile.StageDNS, Ms: 12, OK: true, Detail: "93.184.216.34"},
					{Name: clientprofile.StageNode204, Ms: 1800, OK: true, Detail: "hk01 → generate_204"},
					{Name: clientprofile.StageDirect, Skipped: true, Detail: "skipped"},
				},
				Verdict: clientprofile.VerdictNodeSlow, Summary: "节点本身慢",
			})
		default:
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()
	t.Setenv("HX_PXY_CLIENT_TOKEN_FILE", "")
	var out, errs bytes.Buffer
	if err := runDiagnose([]string{"--api", server.URL, "https://example.com"}, &out, &errs); err != nil {
		t.Fatalf("runDiagnose: %v (%s)", err, errs.String())
	}
	text := out.String()
	for _, want := range []string{"规则 MATCH → 节点选择 → hk01", "DNS", "12 ms", "节点→204", "1800 ms", "跳过", "结论 node_slow: 节点本身慢"} {
		if !strings.Contains(text, want) {
			t.Fatalf("output lacks %q:\n%s", want, text)
		}
	}
	if asked != "https://example.com" {
		t.Fatalf("asked for %q", asked)
	}
}

func TestRunDiagnoseNeedsTheClientLayer(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(writer).Encode(map[string]any{"features": []string{"nodes"}})
	}))
	defer server.Close()
	var out, errs bytes.Buffer
	err := runDiagnose([]string{"--api", server.URL, "example.com"}, &out, &errs)
	if err == nil || !strings.Contains(err.Error(), "no client layer") {
		t.Fatalf("err = %v", err)
	}
}

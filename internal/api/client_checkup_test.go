package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/checkup"
)

type stubCheckup struct {
	runErr  error
	actions []string
}

func (s *stubCheckup) Run(context.Context) (checkup.Report, error) {
	return checkup.Report{Verdict: "fail", First: checkup.CheckMihomo,
		Checks: []checkup.Check{{ID: checkup.CheckMihomo, Status: checkup.StatusFail}}}, s.runErr
}

func (s *stubCheckup) Repair(_ context.Context, action string) (checkup.RepairResult, error) {
	switch action {
	case checkup.ActionOpenEnvFix:
		return checkup.RepairResult{}, checkup.ErrClientAction
	case checkup.ActionApplyConfig:
	default:
		return checkup.RepairResult{}, checkup.ErrUnknownAction
	}
	s.actions = append(s.actions, action)
	return checkup.RepairResult{Action: action, OK: true, Report: checkup.Report{Verdict: "ok"}}, nil
}

func newCheckupTestServer(t *testing.T, stub *stubCheckup) http.Handler {
	t.Helper()
	base, _ := newClientTestServer(t)
	server, err := NewServer(&stubBundleService{}, slog.New(slog.NewTextHandler(io.Discard, nil)),
		WithClient(base.client, testClientToken), WithCheckup(stub))
	if err != nil {
		t.Fatal(err)
	}
	return server.Handler()
}

func TestClientCheckup(t *testing.T) {
	stub := &stubCheckup{}
	handler := newCheckupTestServer(t, stub)
	got := clientRequest(t, handler, http.MethodPost, "/api/v1/client/checkup", "", nil)
	var report checkup.Report
	if got.Code != http.StatusOK || json.Unmarshal(got.Body.Bytes(), &report) != nil || report.First != checkup.CheckMihomo {
		t.Fatalf("checkup: %d %s", got.Code, got.Body.String())
	}
	if got := clientRequest(t, handler, http.MethodPost, "/api/v1/client/checkup", "", map[string]string{"Authorization": ""}); got.Code != http.StatusUnauthorized {
		t.Fatalf("checkup without token: %d", got.Code)
	}
	stub.runErr = checkup.ErrBusy
	if got := clientRequest(t, handler, http.MethodPost, "/api/v1/client/checkup", "", nil); got.Code != http.StatusConflict || clientErrorCode(t, got) != "checkup_busy" {
		t.Fatalf("busy checkup: %d %s", got.Code, got.Body.String())
	}
}

func TestClientCheckupRepair(t *testing.T) {
	stub := &stubCheckup{}
	handler := newCheckupTestServer(t, stub)
	headers := map[string]string{"Content-Type": "application/json"}
	got := clientRequest(t, handler, http.MethodPost, "/api/v1/client/checkup/repair", `{"action":"apply_config"}`, headers)
	if got.Code != http.StatusOK || len(stub.actions) != 1 {
		t.Fatalf("repair: %d %s", got.Code, got.Body.String())
	}
	got = clientRequest(t, handler, http.MethodPost, "/api/v1/client/checkup/repair", `{"action":"stop_verge"}`, headers)
	if got.Code != http.StatusNotFound || clientErrorCode(t, got) != "unknown_action" {
		t.Fatalf("unknown action: %d %s", got.Code, got.Body.String())
	}
	got = clientRequest(t, handler, http.MethodPost, "/api/v1/client/checkup/repair", `{"action":"open_envfix"}`, headers)
	if got.Code != http.StatusBadRequest || clientErrorCode(t, got) != "client_action" {
		t.Fatalf("client action: %d %s", got.Code, got.Body.String())
	}
}

func TestClientCheckupAbsentWithoutService(t *testing.T) {
	server, _ := newClientTestServer(t)
	if got := clientRequest(t, server.Handler(), http.MethodPost, "/api/v1/client/checkup", "", nil); got.Code != http.StatusNotFound {
		t.Fatalf("checkup without service: %d", got.Code)
	}
}

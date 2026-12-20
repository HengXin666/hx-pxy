package api

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
)

func readyAnswer(t *testing.T, check DataplaneReadiness) (int, map[string]string) {
	t.Helper()
	options := []Option{}
	if check != nil {
		options = append(options, WithDataplaneReadiness(check))
	}
	server, err := NewServer(&stubBundleService{}, slog.New(slog.NewTextHandler(io.Discard, nil)), options...)
	if err != nil {
		t.Fatal(err)
	}
	server.SetReady(true)
	response := httptest.NewRecorder()
	server.Handler().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/health/ready", nil))
	body := map[string]string{}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode %q: %v", response.Body.String(), err)
	}
	return response.Code, body
}

func TestReadyReportsDataplaneNotRunning(t *testing.T) {
	code, body := readyAnswer(t, func() (bool, bool) { return true, false })
	if code != http.StatusServiceUnavailable || body["status"] != "not_ready" || body["reason"] != ReadyReasonDataplaneNotRunning {
		t.Fatalf("serving but stopped: %d %v", code, body)
	}
}

func TestReadyIgnoresIdleOrRunningDataplane(t *testing.T) {
	for name, check := range map[string]DataplaneReadiness{
		"idle":    func() (bool, bool) { return false, false },
		"running": func() (bool, bool) { return true, true },
		"unset":   nil,
	} {
		code, body := readyAnswer(t, check)
		if code != http.StatusOK || body["status"] != "ready" || body["reason"] != "" {
			t.Fatalf("%s: %d %v", name, code, body)
		}
	}
}

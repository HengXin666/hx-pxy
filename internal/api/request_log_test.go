package api

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSuccessfulPollsLogAtDebug(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("{}")) })
	failing := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) })
	cases := []struct {
		name    string
		method  string
		path    string
		handler http.Handler
		want    slog.Level
		status  int
	}{
		{"traffic poll", http.MethodGet, "/api/v1/client/traffic", ok, slog.LevelDebug, http.StatusOK},
		{"version poll", http.MethodGet, "/api/v1/system/info", ok, slog.LevelDebug, http.StatusOK},
		{"failed poll", http.MethodGet, "/api/v1/client/traffic", failing, slog.LevelInfo, http.StatusServiceUnavailable},
		{"selection change", http.MethodPut, "/api/v1/proxy-groups/group-a/selection", ok, slog.LevelInfo, http.StatusOK},
		{"other read", http.MethodGet, "/api/v1/client/status", ok, slog.LevelInfo, http.StatusOK},
	}
	for _, tc := range cases {
		recorder := httptest.NewRecorder()
		got := serveLogged(tc.handler, recorder, httptest.NewRequest(tc.method, tc.path, nil))
		if got != tc.want {
			t.Errorf("%s: level %v, want %v", tc.name, got, tc.want)
		}
		if recorder.Code != tc.status {
			t.Errorf("%s: client got status %d, want %d", tc.name, recorder.Code, tc.status)
		}
	}
}

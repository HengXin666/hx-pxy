package clientprofile

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/subscription"
)

// Every row the add dialog can show comes from the real loader's failure, so
// a reworded loader error fails here instead of reaching people as the
// generic fallback.
func TestPlainFetchErrorNamesTheCauseOfRealLoaderFailures(t *testing.T) {
	cases := []struct {
		name    string
		handler http.HandlerFunc
		private bool
		want    string
	}{
		{"expired link", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) }, true, "(404)"},
		{"revoked token", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) }, true, "(403)"},
		{"server error", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) }, true, "(5xx)"},
		{"empty body", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }, true, "内容是空的"},
		{"loopback link, direct only", func(w http.ResponseWriter, _ *http.Request) {}, false, "连不上订阅服务器"},
	}
	loader := subscription.NewDefaultSourceLoader()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(tc.handler)
			defer server.Close()
			_, err := loader.Load(context.Background(), subscription.SourceRemote, subscription.SourceConfig{
				URL: server.URL + "/sub", TimeoutSeconds: 5, AllowPrivate: tc.private,
			}, subscription.FetchCondition{})
			if err == nil {
				t.Fatal("load succeeded")
			}
			plain := plainFetchError(err)
			if !strings.Contains(plain.Error(), tc.want) || strings.HasPrefix(plain.Error(), "订阅下载失败, 检查") {
				t.Fatalf("%q -> %q, want the row with %q", err, plain, tc.want)
			}
			if !errors.Is(plain, err) || !strings.Contains(plain.Error(), err.Error()) {
				t.Fatalf("plain error lost the loader error: %q", plain)
			}
		})
	}
}

// The fallback through hx-fastest is reported after the direct attempt; the
// direct cause picks the row.
func TestPlainFetchErrorReadsTheDirectAttempt(t *testing.T) {
	err := errors.New("direct: subscription server returned HTTP 404; via hx-fastest: subscription network request failed")
	if got := plainFetchError(err).Error(); !strings.Contains(got, "(404)") {
		t.Fatalf("got %q", got)
	}
	err = errors.New("direct: subscription network request failed; via hx-fastest: subscription host resolved to restricted address 127.0.0.1")
	if got := plainFetchError(err).Error(); !strings.Contains(got, "本机或局域网") {
		t.Fatalf("got %q", got)
	}
	if got := plainFetchError(errors.New("something new")).Error(); !strings.HasPrefix(got, "订阅下载失败") {
		t.Fatalf("fallback %q", got)
	}
}

func TestAddingAWebPageSaysItIsNotASubscription(t *testing.T) {
	service, _, _ := newTestService(t, WithNodeConverter(listConverter{err: errors.New("subscription format is not supported")}))
	_, err := service.CreateProfile(context.Background(), CreateProfileRequest{Name: "x", Type: "local",
		Content: "<!doctype html>\n<html><body>login: here</body></html>"}, nil)
	var compileErr *CompileError
	if !errors.As(err, &compileErr) || !strings.Contains(err.Error(), "这不是一份订阅") {
		t.Fatalf("err = %v", err)
	}
}

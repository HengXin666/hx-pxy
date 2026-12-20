package subscription

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestLoadRemoteViaUsesTheLoopbackProxy: the name is resolved by the proxy,
// not on this host, so a host that does not resolve locally still loads.
func TestLoadRemoteViaUsesTheLoopbackProxy(t *testing.T) {
	var seen string
	proxy := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		seen = request.URL.String()
		writer.Header().Set("Subscription-Userinfo", "upload=1; download=2")
		_, _ = writer.Write([]byte("proxies: []\n"))
	}))
	defer proxy.Close()
	loader := NewDefaultSourceLoader()
	address := strings.TrimPrefix(proxy.URL, "http://")
	result, err := loader.LoadRemoteVia(context.Background(), SourceConfig{URL: "http://profile.invalid/sub?token=x"}, FetchCondition{}, address)
	if err != nil {
		t.Fatal(err)
	}
	if string(result.Content) != "proxies: []\n" || seen != "http://profile.invalid/sub?token=x" {
		t.Fatalf("content %q, proxy saw %q", result.Content, seen)
	}
	if result.Metadata.UserInfo == "" {
		t.Fatal("userinfo header lost through the proxy")
	}
}

func TestLoadRemoteViaKeepsThePrivateAddressGuard(t *testing.T) {
	proxy := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		_, _ = writer.Write([]byte("leak"))
	}))
	defer proxy.Close()
	loader := NewDefaultSourceLoader()
	address := strings.TrimPrefix(proxy.URL, "http://")
	for _, target := range []string{"http://127.0.0.1:9/x", "http://localhost/x", "http://192.168.1.1/x"} {
		if _, err := loader.LoadRemoteVia(context.Background(), SourceConfig{URL: target}, FetchCondition{}, address); err == nil {
			t.Fatalf("%s loaded through the proxy", target)
		}
	}
	if _, err := loader.LoadRemoteVia(context.Background(), SourceConfig{URL: "http://example.com/"}, FetchCondition{}, "203.0.113.1:7890"); err == nil {
		t.Fatal("a non-loopback proxy was accepted")
	}
}

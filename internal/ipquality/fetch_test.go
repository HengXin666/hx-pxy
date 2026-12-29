package ipquality

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHTTPFetcherKeepsRedirectAndBoundsBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/away" {
			http.Redirect(w, r, "/app-unavailable-in-region", http.StatusTemporaryRedirect)
			return
		}
		_, _ = w.Write([]byte(strings.Repeat("x", maxBody+10)))
	}))
	defer server.Close()
	fetch := NewHTTPFetcher(http.DefaultTransport)
	away, err := fetch.Get(context.Background(), server.URL+"/away")
	if err != nil || away.Status != http.StatusTemporaryRedirect || away.Location != "/app-unavailable-in-region" {
		t.Fatalf("redirect = %+v, %v", away, err)
	}
	big, err := fetch.Get(context.Background(), server.URL+"/big")
	if err != nil || len(big.Body) != maxBody {
		t.Fatalf("body = %d bytes, %v", len(big.Body), err)
	}
}

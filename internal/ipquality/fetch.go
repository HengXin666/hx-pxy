package ipquality

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
)

// maxBody bounds every answer; a Gemini page is the largest one we read.
const maxBody = 1 << 20

const userAgent = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36"

// Response is one answer read through the node. Redirects are not followed;
// Location carries the target.
type Response struct {
	Status   int
	Location string
	Body     []byte
}

// Fetcher sends one GET through the node under test.
type Fetcher interface {
	Get(ctx context.Context, url string) (Response, error)
}

// FetcherFunc adapts a function to Fetcher.
type FetcherFunc func(ctx context.Context, url string) (Response, error)

func (f FetcherFunc) Get(ctx context.Context, url string) (Response, error) { return f(ctx, url) }

// HTTPFetcher reads through an http.Client whose transport dials the node.
// The client must not follow redirects (CheckRedirect returning
// http.ErrUseLastResponse); NewHTTPFetcher sets that.
type HTTPFetcher struct{ Client *http.Client }

// NewHTTPFetcher wraps transport, which must route through the node.
func NewHTTPFetcher(transport http.RoundTripper) HTTPFetcher {
	return HTTPFetcher{Client: &http.Client{
		Transport:     transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (f HTTPFetcher) Get(ctx context.Context, url string) (Response, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return Response{}, err
	}
	request.Header.Set("User-Agent", userAgent)
	request.Header.Set("Accept-Language", "en-US,en;q=0.9")
	answer, err := f.Client.Do(request)
	if err != nil {
		return Response{}, err
	}
	defer answer.Body.Close()
	body, err := io.ReadAll(io.LimitReader(answer.Body, maxBody))
	if err != nil && !errors.Is(err, io.EOF) {
		return Response{}, fmt.Errorf("read %s: %w", request.URL.Host, err)
	}
	return Response{Status: answer.StatusCode, Location: answer.Header.Get("Location"), Body: body}, nil
}

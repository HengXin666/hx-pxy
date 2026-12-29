package ipaudit

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
)

// maxBody bounds every answer; the guest pages are the largest we read.
const maxBody = 1 << 20

const userAgent = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36"

// Request is one GET through the node; Header carries a user key when a
// source needs one.
type Request struct {
	URL    string
	Header http.Header
}

// Response is one answer read through the node. Redirects are not followed;
// Location carries the target.
type Response struct {
	Status   int
	Location string
	Body     []byte
}

// Fetcher sends one GET through the node under test.
type Fetcher interface {
	Get(ctx context.Context, request Request) (Response, error)
}

// FetcherFunc adapts a function to Fetcher.
type FetcherFunc func(ctx context.Context, request Request) (Response, error)

func (f FetcherFunc) Get(ctx context.Context, request Request) (Response, error) {
	return f(ctx, request)
}

// HTTPFetcher reads through an http.Client whose transport dials the node.
type HTTPFetcher struct{ Client *http.Client }

// NewHTTPFetcher wraps transport, which must route through the node; the
// client does not follow redirects.
func NewHTTPFetcher(transport http.RoundTripper) HTTPFetcher {
	return HTTPFetcher{Client: &http.Client{
		Transport:     transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (f HTTPFetcher) Get(ctx context.Context, request Request) (Response, error) {
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodGet, request.URL, nil)
	if err != nil {
		return Response{}, err
	}
	httpRequest.Header.Set("User-Agent", userAgent)
	httpRequest.Header.Set("Accept-Language", "en-US,en;q=0.9")
	for key, values := range request.Header {
		httpRequest.Header[key] = values
	}
	answer, err := f.Client.Do(httpRequest)
	if err != nil {
		return Response{}, fmt.Errorf("%s: %w", httpRequest.URL.Host, stripURL(err))
	}
	defer answer.Body.Close()
	body, err := io.ReadAll(io.LimitReader(answer.Body, maxBody))
	if err != nil && !errors.Is(err, io.EOF) {
		return Response{}, fmt.Errorf("read %s: %w", httpRequest.URL.Host, stripURL(err))
	}
	return Response{Status: answer.StatusCode, Location: answer.Header.Get("Location"), Body: body}, nil
}

// stripURL drops the request URL from a transport error so a key in the
// query never reaches a report or a log.
func stripURL(err error) error {
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return urlErr.Err
	}
	return err
}

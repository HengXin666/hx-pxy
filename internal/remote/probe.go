package remote

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

// Failure codes of a test or a passthrough (docs/CLIENT_UNIFY.md §6.3).
const (
	CodeUnreachable  = "unreachable"
	CodeUnauthorized = "unauthorized"
	CodeVersionSkew  = "version_skew"
	CodeTLSError     = "tls_error"
)

const (
	testTimeout   = 30 * time.Second
	maxProbeBytes = 1 << 20
)

// Failure is a classified connection failure. Message never carries the key.
type Failure struct {
	Code    string
	Message string
}

func (f *Failure) Error() string { return f.Code + ": " + f.Message }

// DataPlane is the remote data plane summary shown in the server list.
type DataPlane struct {
	State   string `json:"state"`
	Running bool   `json:"running"`
	Version string `json:"version,omitempty"`
}

// Traffic is the remote listeners' traffic since local midnight.
type Traffic struct {
	UploadBytes   int64 `json:"upload_bytes"`
	DownloadBytes int64 `json:"download_bytes"`
}

// TestResult is the outcome of POST /remotes/{id}/test. A failed test is a
// result too (ok false with a code), so the list can show its status light.
type TestResult struct {
	OK        bool       `json:"ok"`
	Code      string     `json:"code,omitempty"`
	Message   string     `json:"message,omitempty"`
	LatencyMS int64      `json:"latency_ms"`
	Version   string     `json:"version,omitempty"`
	Profile   string     `json:"profile,omitempty"`
	Features  []string   `json:"features,omitempty"`
	DataPlane *DataPlane `json:"dataplane,omitempty"`
	Today     *Traffic   `json:"today,omitempty"`
	TestedAt  time.Time  `json:"tested_at"`
}

// remoteInfo is the part of the remote's GET /api/v1/system/info we read.
// Features is a pointer: a daemon older than U1 omits it (version_skew).
type remoteInfo struct {
	Version  string    `json:"version"`
	Profile  string    `json:"profile"`
	Features *[]string `json:"features"`
}

// Test checks connectivity, the API key and the remote's version, and keeps
// the result for the list.
func (s *Service) Test(ctx context.Context, id string) (TestResult, error) {
	ctx, cancel := context.WithTimeout(ctx, testTimeout)
	defer cancel()
	result, err := s.test(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return TestResult{}, err
	}
	result.TestedAt = s.now().UTC()
	if err != nil {
		failure := Classify(err)
		result.OK, result.Code, result.Message = false, failure.Code, failure.Message
	} else {
		result.OK = true
	}
	s.mu.Lock()
	s.lastTests[id] = result
	s.mu.Unlock()
	return result, nil
}

func (s *Service) test(ctx context.Context, id string) (TestResult, error) {
	endpoint, release, err := s.Dial(ctx, id)
	if err != nil {
		return TestResult{}, err
	}
	defer release()
	var result TestResult
	started := time.Now()
	var info remoteInfo
	if err := s.getJSON(ctx, endpoint, "system/info", &info); err != nil {
		return result, err
	}
	result.LatencyMS = time.Since(started).Milliseconds()
	result.Version, result.Profile = info.Version, info.Profile
	if info.Features == nil {
		return result, &Failure{Code: CodeVersionSkew,
			Message: fmt.Sprintf("remote hx-pxyd %s does not report features; update it", info.Version)}
	}
	result.Features = *info.Features
	// system/info is open to loopback callers (an ssh tunnel arrives on the
	// remote's loopback), so the key is proven on a route that needs it.
	var dataPlane DataPlane
	if slices.Contains(result.Features, "dataplane") {
		if err := s.getJSON(ctx, endpoint, "dataplane/status", &dataPlane); err != nil {
			return result, err
		}
		result.DataPlane = &dataPlane
	} else if err := s.getJSON(ctx, endpoint, "backups", &json.RawMessage{}); err != nil {
		return result, err
	}
	if slices.Contains(result.Features, "traffic") {
		result.Today = s.today(ctx, endpoint)
	}
	return result, nil
}

// today sums the listeners' traffic since local midnight; a failure leaves
// the field out rather than failing the test.
func (s *Service) today(ctx context.Context, endpoint Endpoint) *Traffic {
	now := s.now()
	midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	query := url.Values{
		"resource_type": {"listener"}, "limit": {"1000"},
		"from": {midnight.UTC().Format(time.RFC3339)}, "to": {now.UTC().Format(time.RFC3339)},
	}
	var page struct {
		Items []Traffic `json:"items"`
	}
	if err := s.getJSON(ctx, endpoint, "traffic?"+query.Encode(), &page); err != nil {
		return nil
	}
	var total Traffic
	for _, item := range page.Items {
		total.UploadBytes += item.UploadBytes
		total.DownloadBytes += item.DownloadBytes
	}
	return &total
}

func (s *Service) getJSON(ctx context.Context, endpoint Endpoint, path string, into any) error {
	target := endpoint.Base.JoinPath("api", "v1")
	relative, err := url.Parse(path)
	if err != nil {
		return err
	}
	target = target.JoinPath(relative.Path)
	target.Path = "/" + strings.TrimPrefix(target.Path, "/")
	target.RawQuery = relative.RawQuery
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return err
	}
	request.Header.Set("Accept", "application/json")
	if endpoint.APIKey != "" {
		request.Header.Set("Authorization", "Bearer "+endpoint.APIKey)
	}
	response, err := s.transport.RoundTrip(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	switch {
	case response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden:
		return &Failure{Code: CodeUnauthorized, Message: fmt.Sprintf("remote rejected the API key (%d)", response.StatusCode)}
	case response.StatusCode == http.StatusNotFound && path == "system/info":
		return &Failure{Code: CodeVersionSkew, Message: "remote has no /api/v1/system/info; it is not hx-pxyd or too old"}
	case response.StatusCode != http.StatusOK:
		return &Failure{Code: CodeUnreachable, Message: fmt.Sprintf("remote answered %d on %s", response.StatusCode, target.Path)}
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, maxProbeBytes)).Decode(into); err != nil {
		return &Failure{Code: CodeVersionSkew, Message: "remote answered with an unexpected body on " + target.Path}
	}
	return nil
}

// Classify maps a connection error to a failure code. It never includes
// request headers, so the API key cannot leak through it.
func Classify(err error) *Failure {
	var failure *Failure
	if errors.As(err, &failure) {
		return failure
	}
	var unknownAuthority x509.UnknownAuthorityError
	var hostname x509.HostnameError
	var invalid x509.CertificateInvalidError
	var record tls.RecordHeaderError
	var verification *tls.CertificateVerificationError
	switch {
	case errors.As(err, &unknownAuthority), errors.As(err, &hostname), errors.As(err, &invalid),
		errors.As(err, &record), errors.As(err, &verification), strings.Contains(err.Error(), "tls: "):
		return &Failure{Code: CodeTLSError, Message: stripURL(err)}
	case errors.Is(err, context.DeadlineExceeded):
		return &Failure{Code: CodeUnreachable, Message: "remote did not answer in time"}
	default:
		return &Failure{Code: CodeUnreachable, Message: stripURL(err)}
	}
}

// stripURL drops the *url.Error wrapper's method and URL: the message names
// the failure, not the request.
func stripURL(err error) string {
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return urlErr.Err.Error()
	}
	return err.Error()
}

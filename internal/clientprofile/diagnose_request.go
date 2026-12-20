package clientprofile

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"sync"
	"time"
)

// The diagnosis request itself (diagnose.go): one GET through the diagnosis
// listener, timed step by step with httptrace.

// requestTrace is what one proxied GET measured. Durations are zero for a
// step the request never reached.
type requestTrace struct {
	connect, tls, firstByte, ttfb, total time.Duration
	status                               int
	bytes                                int64
	err                                  error
}

// proxiedGet sends one GET through the HTTP proxy at proxyAddress and calls
// whileOpen with the local address of its dial while the response body is
// still open, so the connection is still in the data plane's table.
func proxiedGet(ctx context.Context, proxyAddress, target string, whileOpen func(source string)) requestTrace {
	var mu sync.Mutex
	var source string
	var connectDone, tlsStart, tlsDone, wroteRequest, firstByte time.Time
	mark := func(at *time.Time) {
		mu.Lock()
		*at = time.Now()
		mu.Unlock()
	}
	transport := &http.Transport{
		Proxy: http.ProxyURL(&url.URL{Scheme: "http", Host: proxyAddress}),
		DialContext: func(dialContext context.Context, network, address string) (net.Conn, error) {
			connection, err := (&net.Dialer{Timeout: 2 * time.Second}).DialContext(dialContext, network, address)
			if err == nil {
				mu.Lock()
				source = connection.LocalAddr().String()
				mu.Unlock()
			}
			return connection, err
		},
		DisableKeepAlives:  true,
		DisableCompression: true,
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: diagnoseRequestBudget,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	trace := &httptrace.ClientTrace{
		ConnectDone: func(_, _ string, err error) {
			if err == nil {
				mark(&connectDone)
			}
		},
		TLSHandshakeStart: func() { mark(&tlsStart) },
		TLSHandshakeDone: func(_ tls.ConnectionState, err error) {
			if err == nil {
				mark(&tlsDone)
			}
		},
		WroteRequest:         func(httptrace.WroteRequestInfo) { mark(&wroteRequest) },
		GotFirstResponseByte: func() { mark(&firstByte) },
	}
	var result requestTrace
	request, err := http.NewRequestWithContext(httptrace.WithClientTrace(ctx, trace), http.MethodGet, target, nil)
	if err != nil {
		result.err = err
		return result
	}
	request.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64) hx-pxy-diagnose")
	started := time.Now()
	response, err := client.Do(request)
	if err == nil {
		result.status = response.StatusCode
		result.bytes, err = io.Copy(io.Discard, io.LimitReader(response.Body, diagnoseBodyLimit))
		result.total = time.Since(started)
		mu.Lock()
		local := source
		mu.Unlock()
		if whileOpen != nil {
			whileOpen(local)
		}
		_ = response.Body.Close()
	}
	result.err = err
	mu.Lock()
	defer mu.Unlock()
	between := func(from, to time.Time) time.Duration {
		if from.IsZero() || to.IsZero() || to.Before(from) {
			return 0
		}
		return to.Sub(from)
	}
	result.connect = between(connectDone, tlsStart)
	result.tls = between(tlsStart, tlsDone)
	result.firstByte = between(wroteRequest, firstByte)
	result.ttfb = between(started, firstByte)
	return result
}

// stages turns the trace into the request stages; https adds the CONNECT
// and TLS steps.
func (t requestTrace) stages(https bool) []Stage {
	stages := make([]Stage, 0, 4)
	if https {
		stages = append(stages,
			Stage{Name: StageConnect, Ms: millis(t.connect), OK: t.connect > 0, Detail: "本机监听器应答 CONNECT"},
			Stage{Name: StageTLS, Ms: millis(t.tls), OK: t.tls > 0, Detail: "规则匹配 + 连节点 + 节点连目标 + TLS 握手"})
	}
	stages = append(stages, Stage{Name: StageFirstByte, Ms: millis(t.firstByte), OK: t.firstByte > 0, Detail: "发出请求到收到第一个字节"})
	request := Stage{Name: StageRequest, Ms: millis(t.total), OK: t.err == nil}
	if t.err != nil {
		request.Detail = "请求失败: " + probeErrorText(t.err)
	} else {
		request.Detail = fmt.Sprintf("HTTP %d · 读了 %d 字节", t.status, t.bytes)
	}
	return append(stages, request)
}

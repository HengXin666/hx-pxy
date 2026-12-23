package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"sync/atomic"
	"time"
)

// startingRetryAfter is the Retry-After (seconds) of a request that arrives
// while the daemon is still starting.
const startingRetryAfter = "1"

// managementServer serves the management listener from right after Listen.
// Until ready swaps in the full API it answers from startingHandler, so a
// caller during startup gets an immediate 503 `starting` instead of hanging
// in the listen backlog. It owns the Serve goroutine: errors receives its one
// result, and shutdown (or close on an early return) ends it.
type managementServer struct {
	server  *http.Server
	handler atomic.Pointer[http.Handler]
	errors  chan error
	ended   bool
}

// startManagementServer starts serving listener with startingHandler at once.
func startManagementServer(listener net.Listener, logger *slog.Logger) *managementServer {
	management := &managementServer{errors: make(chan error, 1)}
	starting := startingHandler()
	management.handler.Store(&starting)
	management.server = &http.Server{
		Handler: http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			(*management.handler.Load()).ServeHTTP(writer, request)
		}),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      5 * time.Minute,
		IdleTimeout:       90 * time.Second,
		MaxHeaderBytes:    32 << 10,
	}
	go func() {
		if err := management.server.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
			management.errors <- err
			return
		}
		management.errors <- nil
	}()
	logger.Info("management API answering while starting", "address", listener.Addr().String())
	return management
}

// ready swaps in the full API; requests already in flight finish on the
// starting handler.
func (m *managementServer) ready(handler http.Handler) {
	m.handler.Store(&handler)
}

// shutdown stops the server within timeout and returns Shutdown's error
// joined with Serve's result.
func (m *managementServer) shutdown(timeout time.Duration) error {
	if m.ended {
		return nil
	}
	m.ended = true
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	var shutdownErr error
	if err := m.server.Shutdown(ctx); err != nil {
		shutdownErr = fmt.Errorf("shutdown HTTP server: %w", err)
	}
	return errors.Join(shutdownErr, <-m.errors)
}

// served records that Serve's result was already read from errors (it
// returned on its own), so close does not wait for a second one.
func (m *managementServer) served() { m.ended = true }

// close is the deferred stop for a run that returns before its normal
// shutdown, such as a failed initialization.
func (m *managementServer) close() { _ = m.shutdown(2 * time.Second) }

// startingHandler answers while initialization runs: liveness 200, readiness
// 503 `starting`, everything else 503 `starting` with Retry-After.
func startingHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/health/live", func(writer http.ResponseWriter, _ *http.Request) {
		writeStartingJSON(writer, http.StatusOK, `{"status":"live"}`)
	})
	mux.HandleFunc("/health/ready", func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Retry-After", startingRetryAfter)
		writeStartingJSON(writer, http.StatusServiceUnavailable, `{"status":"not_ready","reason":"starting"}`)
	})
	mux.HandleFunc("/", func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Retry-After", startingRetryAfter)
		writeStartingJSON(writer, http.StatusServiceUnavailable,
			`{"error":{"code":"starting","message":"hx-pxyd is starting; retry shortly","request_id":""}}`)
	})
	return mux
}

func writeStartingJSON(writer http.ResponseWriter, status int, body string) {
	writer.Header().Set("Content-Type", "application/json")
	writer.Header().Set("Cache-Control", "no-store")
	writer.WriteHeader(status)
	_, _ = writer.Write([]byte(body + "\n"))
}

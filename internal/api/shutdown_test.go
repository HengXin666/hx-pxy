package api

import (
	"bufio"
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

// TestShutdownEndsEventStreams: with /api/v1/events and /client/events open,
// Shutdown returns well inside a second and each reader got `restarting`.
// Before BeginShutdown was registered, Shutdown waited for its deadline.
func TestShutdownEndsEventStreams(t *testing.T) {
	server, _ := newClientTestServer(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	httpServer := &http.Server{Handler: server.Handler(), ReadHeaderTimeout: 5 * time.Second}
	httpServer.RegisterOnShutdown(server.BeginShutdown)
	served := make(chan error, 1)
	go func() { served <- httpServer.Serve(listener) }()
	base := "http://" + listener.Addr().String()

	open := func(path string) *bufio.Reader {
		t.Helper()
		request, _ := http.NewRequest(http.MethodGet, base+path, nil)
		request.Header.Set("Authorization", "Bearer "+testClientToken)
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { response.Body.Close() })
		if response.StatusCode != http.StatusOK {
			t.Fatalf("%s: %d", path, response.StatusCode)
		}
		reader := bufio.NewReader(response.Body)
		if name := nextEventName(t, reader); name != "state" {
			t.Fatalf("%s first event = %q", path, name)
		}
		return reader
	}
	global := open(EventsPath)
	client := open("/api/v1/client/events?topics=state")

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	started := time.Now()
	if err := httpServer.Shutdown(ctx); err != nil {
		t.Fatalf("shutdown: %v", err)
	}
	took := time.Since(started)
	if took > time.Second {
		t.Fatalf("shutdown took %s with event streams open", took)
	}
	t.Logf("shutdown took %s with two event streams open", took)
	if err := <-served; !errors.Is(err, http.ErrServerClosed) {
		t.Fatalf("serve: %v", err)
	}
	for name, reader := range map[string]*bufio.Reader{"events": global, "client/events": client} {
		if got := nextEventName(t, reader); got != "restarting" {
			t.Fatalf("%s last event = %q, want restarting", name, got)
		}
	}
}

// nextEventName reads up to the next named SSE event, skipping comments.
func nextEventName(t *testing.T, reader *bufio.Reader) string {
	t.Helper()
	name := ""
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("read event: %v (name so far %q)", err, name)
		}
		line = strings.TrimRight(line, "\n")
		switch {
		case strings.HasPrefix(line, "event: "):
			name = strings.TrimPrefix(line, "event: ")
		case line == "" && name != "":
			return name
		}
	}
}

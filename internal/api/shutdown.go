package api

import (
	"context"
	"net/http"
	"sync"
)

// restartingEvent is the last event of /api/v1/events and /client/events
// when the daemon stops: the reader should reconnect quickly instead of
// treating the stream as lost (CLIENT_API §4).
const restartingEvent = "event: restarting\ndata: {\"reason\":\"shutdown\"}\n\n"

// shutdownSignal is closed once when the HTTP server starts to shut down.
// http.Server.Shutdown does not cancel request contexts, so every long-lived
// stream selects on it too; otherwise one open stream holds Shutdown until
// its deadline. The zero value is ready to use.
type shutdownSignal struct {
	once   sync.Once
	ctx    context.Context
	cancel context.CancelFunc
}

func (sh *shutdownSignal) init() {
	sh.once.Do(func() {
		sh.ctx, sh.cancel = context.WithCancel(context.Background())
	})
}

func (sh *shutdownSignal) context() context.Context {
	sh.init()
	return sh.ctx
}

/*
BeginShutdown ends every open stream: /events streams send `restarting` first,
the other streams just end. Register it with http.Server.RegisterOnShutdown so
Shutdown no longer waits for its deadline. Idempotent.
.agents/notes/implemented/feature/2026-12-23-invisible-daemon-restart.md
*/
func (s *Server) BeginShutdown() {
	s.ready.Store(false)
	s.shutdown.init()
	s.shutdown.cancel()
}

func (s *Server) shuttingDown() <-chan struct{} {
	return s.shutdown.context().Done()
}

// endsOnShutdown runs a streaming handler with a request context that is also
// cancelled when the server shuts down. Only streams use it: an ordinary
// request keeps the graceful finish Shutdown gives it.
func (s *Server) endsOnShutdown(next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		ctx, cancel := context.WithCancel(request.Context())
		defer cancel()
		stop := context.AfterFunc(s.shutdown.context(), cancel)
		defer stop()
		next.ServeHTTP(writer, request.WithContext(ctx))
	})
}

package clientprofile

import (
	"context"
	"net/netip"
	"time"
)

// The data plane's per-connection log during the diagnosis (diagnose.go).
// A request whose exit cannot be dialled never enters the connection table,
// so the table says nothing about it; the log still names its rule, its
// exit and the dial error.

// ConnectionLogEntry is one per-connection log line: a rule match, written
// once the exit is dialled, or a failed dial of the exit.
type ConnectionLogEntry struct {
	Network     string // TCP or UDP
	Source      string // host:port as the data plane saw it
	Destination string // host:port
	Rule        string
	RulePayload string
	// Chains is Mihomo's order, chains[0] the exit. A match line gives the
	// exit and the rule's target; a dial error only the rule's target.
	Chains []string
	Error  string // the dial error; empty on a match line
}

// ConnectionLogReader follows the log until its context ends.
type ConnectionLogReader interface {
	Next(ctx context.Context) (ConnectionLogEntry, error)
	Close() error
}

const (
	// diagnoseLogGrace: how long after the request ends lines are still
	// read (the log is delivered asynchronously).
	diagnoseLogGrace = 300 * time.Millisecond
	// diagnoseLogOpen bounds opening the stream.
	diagnoseLogOpen = time.Second
	// diagnoseLogKeep: the newest entries kept; diagnoseLogMaxRead: lines
	// read before the collector stops on its own.
	diagnoseLogKeep    = 256
	diagnoseLogMaxRead = 20000
)

// logCollector reads the connection log in one goroutine from start until
// stop; a nil collector (the stream did not open) collects nothing.
type logCollector struct {
	cancel  context.CancelFunc
	done    chan struct{}
	entries []ConnectionLogEntry // owned by the goroutine until done closes
}

// startConnectionLog opens the stream before the request is sent, so the
// subscription is in place when the request's lines are written.
func (s *Service) startConnectionLog(ctx context.Context) *logCollector {
	runContext, cancel := context.WithCancel(ctx)
	// The stream lives on runContext; the open is bounded by cancelling it.
	timer := time.AfterFunc(diagnoseLogOpen, cancel)
	reader, err := s.dataplane.OpenConnectionLog(runContext)
	if !timer.Stop() || err != nil {
		cancel()
		if reader != nil {
			_ = reader.Close()
		}
		return nil
	}
	collector := &logCollector{cancel: cancel, done: make(chan struct{})}
	go func() { // owned by the collector; ends on stop's cancel, a read error or the read cap
		defer close(collector.done)
		defer reader.Close()
		for read := 0; read < diagnoseLogMaxRead; read++ {
			entry, err := reader.Next(runContext)
			if err != nil {
				return
			}
			collector.entries = append(collector.entries, entry)
			if len(collector.entries) > diagnoseLogKeep {
				collector.entries = append(collector.entries[:0], collector.entries[1:]...)
			}
		}
	}()
	return collector
}

// stop waits the grace (or the end of ctx), ends the reader and answers what
// it collected.
func (c *logCollector) stop(ctx context.Context, grace time.Duration) []ConnectionLogEntry {
	if c == nil {
		return nil
	}
	timer := time.NewTimer(grace)
	select {
	case <-timer.C:
	case <-ctx.Done():
		timer.Stop()
	case <-c.done:
		timer.Stop()
	}
	c.cancel()
	<-c.done
	return c.entries
}

// pickConnectionLog finds the diagnosis request's lines by the local end of
// its dial. A match line wins (the dial succeeded, maybe after retries);
// otherwise the last dial error.
func pickConnectionLog(entries []ConnectionLogEntry, source string) (ConnectionLogEntry, bool) {
	if source == "" {
		return ConnectionLogEntry{}, false
	}
	var failed ConnectionLogEntry
	found := false
	for _, entry := range entries {
		if !sameSource(entry.Source, source) {
			continue
		}
		if entry.Error == "" {
			return entry, true
		}
		failed, found = entry, true
	}
	return failed, found
}

func sameSource(a, b string) bool {
	left, errLeft := netip.ParseAddrPort(a)
	right, errRight := netip.ParseAddrPort(b)
	if errLeft != nil || errRight != nil {
		return a == b
	}
	return left.Addr().Unmap() == right.Addr().Unmap() && left.Port() == right.Port()
}

// mergeConnectionLog fills the rule and chain from the log when the
// connection table did not have the request, and answers the dial error of
// a failed request, also noted on its request stage.
func mergeConnectionLog(result *DiagnoseResult, entries []ConnectionLogEntry, source string) string {
	entry, found := pickConnectionLog(entries, source)
	if !found {
		return ""
	}
	if len(result.Chains) == 0 && len(entry.Chains) > 0 {
		result.Rule, result.RulePayload = entry.Rule, entry.RulePayload
		result.Chains = append([]string{}, entry.Chains...)
	}
	if entry.Error == "" || len(entry.Chains) == 0 {
		return ""
	}
	last := len(result.Stages) - 1
	if last >= 0 && result.Stages[last].Name == StageRequest && !result.Stages[last].OK {
		result.Stages[last].Detail += " · Mihomo 拨号 " + entry.Chains[0] + " 失败: " + shortDialError(entry.Error)
	}
	return entry.Error
}

// shortDialError keeps a dial error to one readable line.
func shortDialError(text string) string {
	const limit = 160
	runes := []rune(text)
	if len(runes) > limit {
		return string(runes[:limit]) + "…"
	}
	return text
}

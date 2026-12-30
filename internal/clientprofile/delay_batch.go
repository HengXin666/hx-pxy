package clientprofile

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
)

// DelayBatchConcurrency bounds the URL delay tests in flight across every
// batch at once: one per Mihomo outbound dial, so a 6000-node GLOBAL finishes
// in minutes without flooding the user's own connections.
const DelayBatchConcurrency = 64

// MaxDelayBatch bounds the names of one batch.
const MaxDelayBatch = 20000

// DelayBatchRequest is the body of POST /proxies/delay.
type DelayBatchRequest struct {
	Names     []string `json:"names"`
	URL       string   `json:"url"`
	TimeoutMs int      `json:"timeoutMs"`
}

// DelayBatchResult is one line of the stream; 0 is a timeout.
type DelayBatchResult struct {
	Name  string `json:"name"`
	Delay int    `json:"delay"`
}

/*
整组 URL 测速由守护进程用有界 worker 池跑, 结果逐行流回; 前端不再一个节点一个请求
.agents/notes/implemented/feature/2026-12-19-client-latency-streaming.md
*/
func (s *Service) ProxyDelays(parent context.Context, request DelayBatchRequest, each func(DelayBatchResult) error) error {
	if err := s.requireDataplane(); err != nil {
		return err
	}
	defer s.userTest()()
	target, timeout, err := DelayRequest{URL: request.URL, TimeoutMs: request.TimeoutMs}.normalize()
	if err != nil {
		return err
	}
	names, err := batchNames(request.Names)
	if err != nil {
		return err
	}
	defer s.events.notifyGroups()
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	var failure error
	var failOnce sync.Once
	fail := func(err error) {
		failOnce.Do(func() { failure = err })
		cancel()
	}
	results := make(chan DelayBatchResult)
	go func() {
		var workers sync.WaitGroup
		defer func() {
			workers.Wait()
			close(results)
		}()
		for _, name := range names {
			select {
			case s.delaySlots <- struct{}{}:
			case <-ctx.Done():
				return
			}
			workers.Add(1)
			go func() {
				defer workers.Done()
				defer func() { <-s.delaySlots }()
				delay, err := s.dataplane.ProxyDelay(ctx, name, target, timeout)
				if err != nil && !errors.Is(err, ErrNotFound) {
					fail(err)
					return
				}
				select {
				case results <- DelayBatchResult{Name: name, Delay: delay}:
				case <-ctx.Done():
				}
			}()
		}
	}()
	for result := range results {
		if ctx.Err() != nil {
			continue
		}
		if err := each(result); err != nil {
			fail(err)
		}
	}
	if failure != nil {
		return failure
	}
	return parent.Err()
}

func batchNames(names []string) ([]string, error) {
	if len(names) == 0 {
		return nil, fmt.Errorf("%w: names is required", ErrInvalid)
	}
	if len(names) > MaxDelayBatch {
		return nil, fmt.Errorf("%w: at most %d names", ErrInvalid, MaxDelayBatch)
	}
	seen := make(map[string]struct{}, len(names))
	unique := make([]string, 0, len(names))
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name == "" {
			return nil, fmt.Errorf("%w: names must not be empty", ErrInvalid)
		}
		if _, dup := seen[name]; dup {
			continue
		}
		seen[name] = struct{}{}
		unique = append(unique, name)
	}
	return unique, nil
}

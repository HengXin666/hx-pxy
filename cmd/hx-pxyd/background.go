package main

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"time"
)

// backgroundRestart is the in-place restart backoff of a background task.
type backgroundRestart struct {
	initial time.Duration // wait before the first restart
	max     time.Duration // backoff cap
	healthy time.Duration // a run at least this long resets the backoff to initial
}

var defaultBackgroundRestart = backgroundRestart{initial: time.Second, max: time.Minute, healthy: time.Minute}

// superviseBackground runs task until ctx ends. A panic or a return (error or
// nil) while ctx is live restarts the task after a backoff instead of taking
// the process, and with it the data plane, down. It returns the error of the
// run that ended with ctx, so shutdown still reports a failed flush.
/*
后台任务出错原地重启, 不再带走数据面
#95 R14
*/
func superviseBackground(ctx context.Context, logger *slog.Logger, name string, task func(context.Context) error, policy backgroundRestart) error {
	delay := policy.initial
	for {
		started := time.Now()
		err := runBackgroundOnce(ctx, logger, name, task)
		if ctx.Err() != nil {
			if err != nil {
				logger.Error("background task exited", "task", name, "error", err)
			}
			return err
		}
		if time.Since(started) >= policy.healthy {
			delay = policy.initial
		}
		logger.Error("background task exited; restarting", "task", name, "error", err, "retry_in", delay.String())
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
		}
		delay = min(delay*2, policy.max)
	}
}

// runBackgroundOnce turns a panic of one run into an error.
func runBackgroundOnce(ctx context.Context, logger *slog.Logger, name string, task func(context.Context) error) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("background task %s panicked", name)
			logger.Error("background task panicked", "task", name, "panic_type", fmt.Sprintf("%T", recovered), "stack", string(debug.Stack()))
		}
	}()
	return task(ctx)
}

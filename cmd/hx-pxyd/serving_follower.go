package main

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"
)

// dataPlaneFollower is what servingFollower drives; clientprofile.Service
// implements it.
type dataPlaneFollower interface {
	FollowDataPlane(ctx context.Context, serving bool) error
}

// servingFollowTimeout bounds one desktop proxy write.
const servingFollowTimeout = 10 * time.Second

// servingFollower 让桌面系统代理跟随数据面 (issue #51 R7): 数据面没在服务时恢复
// 桌面原来的代理, 恢复服务后按存储的开关重新写入。
//
// Manager 的回调 (observe) 可能在 clientprofile.Service 持有自己的锁、经 Apply
// 回调过来时被调用, 所以它只记下最新状态并唤醒自己的 goroutine, 从不同步调用
// Service; 唤醒通道容量 1、只保留最新值, 有界。goroutine 由本结构所有, stop 退出。
type servingFollower struct {
	target  dataPlaneFollower
	logger  *slog.Logger
	serving atomic.Bool
	wake    chan struct{}
	cancel  context.CancelFunc
	done    chan struct{}
	once    sync.Once
}

func newServingFollower(target dataPlaneFollower, logger *slog.Logger) *servingFollower {
	follower := &servingFollower{target: target, logger: logger, wake: make(chan struct{}, 1)}
	follower.serving.Store(true)
	return follower
}

// observe is the Manager's serving hook; it never blocks.
func (f *servingFollower) observe(serving bool) {
	f.serving.Store(serving)
	select {
	case f.wake <- struct{}{}:
	default:
	}
}

// start runs the follower until stop; a change observed before start is
// handled as soon as it runs.
func (f *servingFollower) start() {
	f.once.Do(func() {
		ctx, cancel := context.WithCancel(context.Background())
		f.cancel = cancel
		f.done = make(chan struct{})
		go f.run(ctx)
	})
}

func (f *servingFollower) run(ctx context.Context) {
	defer close(f.done)
	for {
		select {
		case <-ctx.Done():
			return
		case <-f.wake:
			f.follow(ctx, f.serving.Load())
		}
	}
}

func (f *servingFollower) follow(ctx context.Context, serving bool) {
	followContext, cancel := context.WithTimeout(ctx, servingFollowTimeout)
	defer cancel()
	if err := f.target.FollowDataPlane(followContext, serving); err != nil {
		f.logger.Error("system proxy did not follow the data plane", "component", "sysproxy", "serving", serving, "error", err)
		return
	}
	if serving {
		f.logger.Info("data plane serving again; system proxy reconciled with the stored switch", "component", "sysproxy")
	} else {
		f.logger.Warn("no data plane is serving; desktop proxy restored so it does not point at a dead port", "component", "sysproxy")
	}
}

// stop ends the goroutine and waits for a write in progress.
func (f *servingFollower) stop() {
	if f.cancel == nil {
		return
	}
	f.cancel()
	<-f.done
}

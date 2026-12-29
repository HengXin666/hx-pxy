package api

import (
	"context"
	"sync"
	"time"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
	"github.com/HengXin666/hx-pxy/internal/clientprofile/groupsdelta"
)

// groupsReadTimeout bounds one shared read; it does not follow the context
// of the stream that started it, because the other streams wait on it too.
const groupsReadTimeout = 15 * time.Second

// groupsFrame is the group list as one read found it, shared by every event
// stream: its event encodings and its diff from the frame installed before
// it are made once, by whichever stream asks first.
type groupsFrame struct {
	seq        uint64 // unique per frame, so a stream can tell frames apart
	generation uint64 // the groups change generation the read started at
	groups     []clientprofile.Group

	prevSeq    uint64
	prevGroups []clientprofile.Group // nil when no frame came before

	fullOnce, summaryOnce, diffOnce sync.Once
	full, summary                   []byte
	changes                         []groupsdelta.Change
	order                           []string
}

func (f *groupsFrame) fullEvent() []byte {
	f.fullOnce.Do(func() { f.full, _ = encodeEvent("groups", f.groups) })
	return f.full
}

func (f *groupsFrame) summaryEvent() []byte {
	f.summaryOnce.Do(func() { f.summary, _ = encodeEvent("groups.summary", clientprofile.SummarizeGroups(f.groups)) })
	return f.summary
}

// diffFrom is the change from last to this frame; it is computed once for
// every stream whose last frame is the one installed before this.
func (f *groupsFrame) diffFrom(last *groupsFrame) ([]groupsdelta.Change, []string) {
	if f.prevGroups == nil || last.seq != f.prevSeq {
		return groupsdelta.Diff(last.groups, f.groups)
	}
	f.diffOnce.Do(func() { f.changes, f.order = groupsdelta.Diff(f.prevGroups, f.groups) })
	return f.changes, f.order
}

type groupsRead struct {
	generation uint64
	done       chan struct{}
	frame      *groupsFrame
	err        error
}

// groupsFeed is the one group list behind every event stream (issue #159):
// a change signal wakes every stream, the first one reads the data plane and
// the rest wait for that read, so one change costs one read and one decode.
type groupsFeed struct {
	read       func(context.Context) ([]clientprofile.Group, error)
	generation func() uint64

	mu      sync.Mutex
	seq     uint64
	current *groupsFrame // the newest frame read
	pending *groupsRead  // the read in flight, if any
}

func newGroupsFeed(read func(context.Context) ([]clientprofile.Group, error), generation func() uint64) *groupsFeed {
	return &groupsFeed{read: read, generation: generation}
}

/**
 * 每次组变更只读一次数据面, 各条事件流共用这一帧和它的编码与差分
 * .agents/notes/implemented/feature/2026-12-29-shared-groups-feed.md
 */
func (f *groupsFeed) frame(ctx context.Context, fresh bool) (*groupsFrame, error) {
	generation := f.generation()
	f.mu.Lock()
	if current := f.current; !fresh && current != nil && current.generation == generation {
		f.mu.Unlock()
		return current, nil
	}
	read, leader := f.pending, false
	if read == nil || read.generation != generation {
		read, leader = &groupsRead{generation: generation, done: make(chan struct{})}, true
		f.pending = read
	}
	f.mu.Unlock()
	if leader {
		f.run(ctx, read)
	}
	select {
	case <-read.done:
		return read.frame, read.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (f *groupsFeed) run(ctx context.Context, read *groupsRead) {
	readCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), groupsReadTimeout)
	groups, err := f.read(readCtx)
	cancel()
	f.mu.Lock()
	defer f.mu.Unlock()
	defer close(read.done)
	if f.pending == read {
		f.pending = nil
	}
	if err != nil {
		read.err = err
		return
	}
	f.seq++
	frame := &groupsFrame{seq: f.seq, generation: read.generation, groups: groups}
	// A read that finishes after a newer one was installed answers its own
	// waiters only; the newer frame stays current.
	if current := f.current; current == nil || current.generation <= read.generation {
		if current != nil {
			frame.prevSeq, frame.prevGroups = current.seq, current.groups
		}
		f.current = frame
	}
	read.frame = frame
}

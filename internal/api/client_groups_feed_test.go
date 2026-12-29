package api

import (
	"context"
	"encoding/json"
	"reflect"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
	"github.com/HengXin666/hx-pxy/internal/clientprofile/groupsdelta"
)

// scriptedGroups is a data plane read that answers pool(state) and can hold
// every read until released.
type scriptedGroups struct {
	generation atomic.Uint64
	state      atomic.Int64
	reads      atomic.Int64
	gate       chan struct{}
}

func (s *scriptedGroups) feed() *groupsFeed {
	return newGroupsFeed(func(context.Context) ([]clientprofile.Group, error) {
		s.reads.Add(1)
		if s.gate != nil {
			<-s.gate
		}
		return pool(10, int(s.state.Load())), nil
	}, s.generation.Load)
}

func TestGroupsFeedReadsOncePerChangeForEveryStream(t *testing.T) {
	source := &scriptedGroups{gate: make(chan struct{})}
	feed := source.feed()
	source.generation.Add(1)
	frames := make([]*groupsFrame, 3)
	var waiting sync.WaitGroup
	for i := range frames {
		waiting.Add(1)
		go func() {
			defer waiting.Done()
			frame, err := feed.frame(context.Background(), false)
			if err != nil {
				t.Error(err)
			}
			frames[i] = frame
		}()
	}
	for source.reads.Load() == 0 { // the first stream is reading; the others join its read
		runtime.Gosched()
	}
	close(source.gate)
	waiting.Wait()
	if source.reads.Load() != 1 || frames[0] != frames[1] || frames[1] != frames[2] {
		t.Fatalf("reads = %d, frames shared = %v, want one read for three streams", source.reads.Load(), frames[0] == frames[1] && frames[1] == frames[2])
	}
	if again, _ := feed.frame(context.Background(), false); again != frames[0] || source.reads.Load() != 1 {
		t.Fatal("a wake-up with no new change read the data plane again")
	}
	source.generation.Add(1)
	if next, _ := feed.frame(context.Background(), false); next == frames[0] || source.reads.Load() != 2 {
		t.Fatal("a new change did not read the data plane")
	}
	if _, _ = feed.frame(context.Background(), true); source.reads.Load() != 3 {
		t.Fatal("an opening stream did not read the data plane now")
	}
}

// Streams that last saw different frames each get the change from their own
// frame, while the ones on the previous frame share one diff.
func TestGroupsFeedDeltaPerStreamFromSharedFrames(t *testing.T) {
	source := &scriptedGroups{}
	feed := source.feed()
	next := func(state int) *groupsFrame {
		source.state.Store(int64(state))
		source.generation.Add(1)
		frame, err := feed.frame(context.Background(), false)
		if err != nil {
			t.Fatal(err)
		}
		return frame
	}
	early, late := recordingGroupsWith(clientTopics{groupsDelta: true}), recordingGroupsWith(clientTopics{groupsDelta: true})
	early.stream.push(next(20))
	early.stream.push(next(30))
	late.stream.push(next(40))
	for _, state := range []int{50, 60} {
		frame := next(state)
		early.stream.push(frame)
		late.stream.push(frame)
	}
	for _, recorded := range []recorded{early, late} {
		if mirror := replay(t, *recorded.sent); !reflect.DeepEqual(mirror, pool(10, 60)) {
			t.Fatalf("mirror %+v, want %+v", mirror, pool(10, 60))
		}
	}
}

type recorded struct {
	stream *streamGroups
	sent   *[]sentEvent
}

func recordingGroupsWith(topics clientTopics) recorded {
	stream, sent := recordingGroups(topics)
	return recorded{stream, sent}
}

func replay(t *testing.T, sent []sentEvent) []clientprofile.Group {
	t.Helper()
	var snapshot groupsdelta.Snapshot
	if len(sent) == 0 || sent[0].name != "groups.snapshot" || json.Unmarshal([]byte(sent[0].data), &snapshot) != nil {
		t.Fatalf("first event: %+v", sent)
	}
	mirror, version := snapshot.Groups, snapshot.Version
	for _, event := range sent[1:] {
		var delta groupsdelta.Delta
		if json.Unmarshal([]byte(event.data), &delta) != nil || delta.From != version {
			t.Fatalf("delta event %+v after version %d", event, version)
		}
		mirror, version = groupsdelta.Apply(mirror, delta), delta.Version
	}
	return mirror
}

func TestGroupsFeedKeepsTheNewerFrameWhenAnOlderReadEndsLast(t *testing.T) {
	var generation atomic.Uint64
	release := make(chan struct{})
	started := make(chan struct{})
	slow := true
	var mu sync.Mutex
	feed := newGroupsFeed(func(context.Context) ([]clientprofile.Group, error) {
		mu.Lock()
		first := slow
		slow = false
		mu.Unlock()
		if first {
			close(started)
			<-release
			return pool(1), nil
		}
		return pool(2), nil
	}, generation.Load)
	generation.Add(1)
	older := make(chan *groupsFrame)
	go func() {
		frame, _ := feed.frame(context.Background(), false)
		older <- frame
	}()
	<-started
	generation.Add(1)
	newer, err := feed.frame(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	close(release)
	if frame := <-older; frame.groups[0].All[0].Delay != 1 {
		t.Fatalf("the older read's waiters got %+v", frame.groups)
	}
	if current, _ := feed.frame(context.Background(), false); current != newer {
		t.Fatal("the older read replaced the newer frame")
	}
}

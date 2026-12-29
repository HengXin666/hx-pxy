package api

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
	"github.com/HengXin666/hx-pxy/internal/clientprofile/groupsdelta"
)

type sentEvent struct{ name, data string }

func recordingGroups(topics clientTopics) (*streamGroups, *[]sentEvent) {
	var sent []sentEvent
	send := func(chunk []byte) bool {
		lines := strings.SplitN(strings.TrimSuffix(string(chunk), "\n\n"), "\n", 2)
		sent = append(sent, sentEvent{strings.TrimPrefix(lines[0], "event: "), strings.TrimPrefix(lines[1], "data: ")})
		return true
	}
	emit := func(name string, value any) bool {
		chunk, err := encodeEvent(name, value)
		return err == nil && send(chunk)
	}
	return &streamGroups{topics: topics, emit: emit, send: send}, &sent
}

// framesOf reads each list through one feed, one change apart, so the
// frames chain the way a running daemon's do.
func framesOf(t *testing.T, lists ...[]clientprofile.Group) []*groupsFrame {
	t.Helper()
	var generation uint64
	next := 0
	feed := newGroupsFeed(func(context.Context) ([]clientprofile.Group, error) {
		next++
		return lists[next-1], nil
	}, func() uint64 { return generation })
	frames := make([]*groupsFrame, len(lists))
	for i := range lists {
		generation++
		frame, err := feed.frame(context.Background(), false)
		if err != nil {
			t.Fatal(err)
		}
		frames[i] = frame
	}
	return frames
}

func pool(delays ...int) []clientprofile.Group {
	members := make([]clientprofile.GroupMember, len(delays))
	for i, delay := range delays {
		members[i] = clientprofile.GroupMember{Name: string(rune('a' + i)), Type: "vless", Delay: delay, Alive: delay > 0}
	}
	return []clientprofile.Group{{Name: "pool", Type: "select", Now: "a", All: members}}
}

func TestGroupsDeltaStreamSnapshotThenChangesOnly(t *testing.T) {
	groups, sent := recordingGroups(clientTopics{groupsDelta: true})
	states := [][]clientprofile.Group{pool(10, 20, 30), pool(10, 20, 30), pool(10, 99, 30), pool(10, 99, 0)}
	for _, frame := range framesOf(t, states...) {
		if !groups.push(frame) {
			t.Fatal("push failed")
		}
	}
	if len(*sent) != 3 {
		t.Fatalf("want snapshot and two deltas, got %+v", *sent)
	}
	var snapshot groupsdelta.Snapshot
	if (*sent)[0].name != "groups.snapshot" || json.Unmarshal([]byte((*sent)[0].data), &snapshot) != nil || snapshot.Version != 1 {
		t.Fatalf("first event: %+v", (*sent)[0])
	}
	mirror := snapshot.Groups
	version := snapshot.Version
	for _, event := range (*sent)[1:] {
		var delta groupsdelta.Delta
		if event.name != "groups.delta" || json.Unmarshal([]byte(event.data), &delta) != nil || delta.From != version {
			t.Fatalf("delta event: %+v", event)
		}
		if strings.Contains(event.data, `"name":"a"`) {
			t.Fatalf("unchanged member a was sent: %s", event.data)
		}
		mirror, version = groupsdelta.Apply(mirror, delta), delta.Version
	}
	if !reflect.DeepEqual(mirror, states[len(states)-1]) {
		t.Fatalf("mirror %+v != latest %+v", mirror, states[len(states)-1])
	}
}

func TestGroupsFullAndSummarySkipUnchangedContent(t *testing.T) {
	groups, sent := recordingGroups(clientTopics{groups: true, groupsSummary: true})
	for _, frame := range framesOf(t, pool(10, 20), pool(10, 20), pool(10, 30)) {
		groups.push(frame)
	}
	var names []string
	for _, event := range *sent {
		names = append(names, event.name)
	}
	if want := []string{"groups", "groups.summary", "groups"}; !reflect.DeepEqual(names, want) {
		t.Fatalf("events %v, want %v (b is not the current member, so the summary stays)", names, want)
	}
}

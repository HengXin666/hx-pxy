package api

import (
	"bytes"

	"github.com/HengXin666/hx-pxy/internal/clientprofile/groupsdelta"
)

// streamGroups is one event stream's group topics. It belongs to the
// stream's handler goroutine and remembers what this stream last sent; the
// frames it sends are shared by every stream (client_groups_feed.go).
type streamGroups struct {
	topics clientTopics
	emit   func(name string, value any) bool
	send   func(chunk []byte) bool

	sentFull, sentSummary []byte
	version               uint64
	last                  *groupsFrame // the frame this stream last pushed
}

/**
 * 同一份内容不重复推; groups.delta 先发快照, 之后只发变化
 * .agents/notes/implemented/feature/2026-12-28-groups-delta-stream.md
 */
func (g *streamGroups) push(frame *groupsFrame) bool {
	if frame == g.last {
		return true
	}
	last := g.last
	g.last = frame
	if g.topics.groups && !g.once(frame.fullEvent(), &g.sentFull) {
		return false
	}
	if g.topics.groupsSummary && !g.once(frame.summaryEvent(), &g.sentSummary) {
		return false
	}
	if !g.topics.groupsDelta {
		return true
	}
	if last == nil {
		g.version = 1
		return g.emit("groups.snapshot", groupsdelta.Snapshot{Version: g.version, Groups: frame.groups})
	}
	changes, order := frame.diffFrom(last)
	if len(changes) == 0 && order == nil {
		return true
	}
	delta := groupsdelta.Delta{From: g.version, Version: g.version + 1, Order: order, Changes: changes}
	g.version = delta.Version
	return g.emit("groups.delta", delta)
}

// once sends an encoded event unless it equals the one this stream sent last.
func (g *streamGroups) once(chunk []byte, sent *[]byte) bool {
	if chunk == nil {
		return false
	}
	if bytes.Equal(chunk, *sent) {
		return true
	}
	*sent = chunk
	return g.send(chunk)
}

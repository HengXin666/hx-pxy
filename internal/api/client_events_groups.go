package api

import (
	"bytes"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
	"github.com/HengXin666/hx-pxy/internal/clientprofile/groupsdelta"
)

// streamGroups is one event stream's group topics. It belongs to the
// stream's handler goroutine: what it remembers is what this stream last
// sent, so nothing is shared between streams.
type streamGroups struct {
	topics clientTopics
	emit   func(name string, value any) bool
	send   func(chunk []byte) bool

	sentFull, sentSummary []byte
	version               uint64
	last                  []clientprofile.Group
}

/**
 * 同一份内容不重复推; groups.delta 先发快照, 之后只发变化
 * .agents/notes/implemented/feature/2026-12-28-groups-delta-stream.md
 */
func (g *streamGroups) push(list []clientprofile.Group) bool {
	if g.topics.groups && !g.once("groups", list, &g.sentFull) {
		return false
	}
	if g.topics.groupsSummary && !g.once("groups.summary", clientprofile.SummarizeGroups(list), &g.sentSummary) {
		return false
	}
	if !g.topics.groupsDelta {
		return true
	}
	if g.version == 0 {
		g.version, g.last = 1, list
		return g.emit("groups.snapshot", groupsdelta.Snapshot{Version: g.version, Groups: list})
	}
	changes, order := groupsdelta.Diff(g.last, list)
	if len(changes) == 0 && order == nil {
		return true
	}
	delta := groupsdelta.Delta{From: g.version, Version: g.version + 1, Order: order, Changes: changes}
	g.version, g.last = delta.Version, list
	return g.emit("groups.delta", delta)
}

// once sends an event unless its encoding equals the one this stream sent last.
func (g *streamGroups) once(name string, value any, sent *[]byte) bool {
	chunk, err := encodeEvent(name, value)
	if err != nil {
		return false
	}
	if bytes.Equal(chunk, *sent) {
		return true
	}
	*sent = chunk
	return g.send(chunk)
}

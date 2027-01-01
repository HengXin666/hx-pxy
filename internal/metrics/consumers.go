package metrics

import (
	"sort"
	"time"

	"github.com/HengXin666/hx-pxy/internal/store"
)

// maxConsumersPerListener bounds what one listener remembers about who dialed
// it; the least recently seen is dropped first.
const maxConsumersPerListener = 16

// Consumer is one program (or, without a process, one source address) that
// connected through a listener since the daemon started.
type Consumer struct {
	Key         string    `json:"key"`
	Process     string    `json:"process,omitempty"`
	ProcessPath string    `json:"process_path,omitempty"`
	SourceIP    string    `json:"source_ip,omitempty"`
	Connections int64     `json:"connections"`
	Active      int64     `json:"active"`
	LastSeen    time.Time `json:"last_seen"`
}

// consumerBook is kept in memory only: which programs use which listener.
// It is rebuilt from live connections after a restart.
type consumerBook map[string]map[string]*Consumer

func consumerKey(detail ConnectionDetail) string {
	switch {
	case detail.ProcessPath != "":
		return detail.ProcessPath
	case detail.Process != "":
		return detail.Process
	case detail.SourceIP != "":
		return "ip:" + detail.SourceIP
	}
	return ""
}

// observe records one connection on the listener resources it went through.
/*
出口组谁在用: 用量采样顺带按监听器记下拨进来的进程, 只在内存, 每个监听器最多 16 个
.agents/notes/implemented/feature/2027-01-01-egress-consumers.md
*/
func (book consumerBook) observe(connection Connection, isNew bool, now time.Time) {
	key := consumerKey(connection.Detail)
	if key == "" {
		return
	}
	seen := map[string]bool{}
	for _, resource := range connection.Resources {
		if resource.Type != store.TrafficResourceListener || resource.ID == "" || seen[resource.ID] {
			continue
		}
		seen[resource.ID] = true
		consumers := book[resource.ID]
		if consumers == nil {
			consumers = map[string]*Consumer{}
			book[resource.ID] = consumers
		}
		entry := consumers[key]
		if entry == nil {
			if len(consumers) >= maxConsumersPerListener {
				dropOldest(consumers)
			}
			entry = &Consumer{Key: key, Process: connection.Detail.Process, ProcessPath: connection.Detail.ProcessPath}
			if connection.Detail.ProcessPath == "" && connection.Detail.Process == "" {
				entry.SourceIP = connection.Detail.SourceIP
			}
			consumers[key] = entry
		}
		if isNew {
			entry.Connections++
		}
		entry.Active++
		entry.LastSeen = now
	}
}

func dropOldest(consumers map[string]*Consumer) {
	oldest := ""
	for key, entry := range consumers {
		if oldest == "" || entry.LastSeen.Before(consumers[oldest].LastSeen) {
			oldest = key
		}
	}
	delete(consumers, oldest)
}

func (book consumerBook) resetActive() {
	for _, consumers := range book {
		for _, entry := range consumers {
			entry.Active = 0
		}
	}
}

// ListenerConsumers copies who used each listener, most recently seen first.
func (s *Service) ListenerConsumers() map[string][]Consumer {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string][]Consumer, len(s.consumers))
	for id, consumers := range s.consumers {
		list := make([]Consumer, 0, len(consumers))
		for _, entry := range consumers {
			list = append(list, *entry)
		}
		sort.Slice(list, func(i, j int) bool {
			if !list[i].LastSeen.Equal(list[j].LastSeen) {
				return list[i].LastSeen.After(list[j].LastSeen)
			}
			return list[i].Key < list[j].Key
		})
		out[id] = list
	}
	return out
}

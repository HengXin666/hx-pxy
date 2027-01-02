package main

import (
	"context"
	"log/slog"

	"github.com/HengXin666/hx-pxy/internal/dataplane/mihomo"
	"github.com/HengXin666/hx-pxy/internal/switchclose"
)

// switchClose is the one close path every exit change takes (#254) and the
// watcher that notices the changes nobody asked for. The mode is the client
// settings' switchClose when the client layer is on, the default (smart)
// otherwise.
type switchClose struct {
	closer  *switchclose.Closer
	watcher *switchclose.Watcher
}

/*
所有换出口的路径走同一条关闭路径; smart 模式旧成员还通时保留长连接
.agents/notes/implemented/feature/2027-01-02-switch-close-paths.md
*/
func newSwitchClose(manager *mihomo.Manager, client *clientProfile, logger *slog.Logger) switchClose {
	mode := func(context.Context) switchclose.Mode { return switchclose.DefaultMode }
	if client != nil {
		mode = client.service.SwitchCloseMode
	}
	closer := switchclose.New(manager.SwitchController(), switchclose.WithMode(mode), switchclose.WithLogger(logger))
	watcher := switchclose.NewWatcher(closer, manager, 0)
	manager.SetAppliedHook(watcher.Applied)
	if client != nil {
		client.service.SetSwitchCloser(closer)
	}
	return switchClose{closer: closer, watcher: watcher}
}

// selector is what residential rotation selects through: a rotation closes
// what the channel's group left.
func (s switchClose) selector(manager *mihomo.Manager) switchclose.Selecting {
	return switchclose.Selecting{Closer: s.closer, Selector: manager, Now: manager.GroupNow, Reason: switchclose.ReasonResidential}
}

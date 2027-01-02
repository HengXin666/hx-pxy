package api

import (
	"context"

	"github.com/HengXin666/hx-pxy/internal/switchclose"
)

// WithSwitchCloser makes a group selection close what the group left
// (internal/switchclose); without it a selection closes nothing.
func WithSwitchCloser(closer *switchclose.Closer) Option {
	return func(server *Server) error {
		server.switchCloser = closer
		return nil
	}
}

// selectWithClose selects member in group through the switch close path:
// the member the group was on comes from the live data plane, and the
// connections still on it close by the owner's mode (#254).
/*
所有换出口的路径走同一条关闭路径; smart 模式旧成员还通时保留长连接
.agents/notes/implemented/feature/2027-01-02-switch-close-paths.md
*/
func (s *Server) selectWithClose(ctx context.Context, group, member string) error {
	if s.switchCloser == nil {
		return s.dataplane.SelectProxy(ctx, group, member)
	}
	return switchclose.Selecting{
		Closer: s.switchCloser, Selector: s.dataplane, Reason: switchclose.ReasonUser,
		Now: func(ctx context.Context, group string) (string, error) {
			live, err := s.dataplane.ReadGroup(ctx, group)
			return live.Now, err
		},
	}.SelectProxy(ctx, group, member)
}

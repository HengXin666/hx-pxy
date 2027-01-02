package switchclose

import "context"

// Selector points a select group at one of its members.
type Selector interface {
	SelectProxy(ctx context.Context, group, member string) error
}

// Selecting is a Selector whose every selection takes the close path: it
// reads the member the group is on, selects, and closes what the group left
// when the member changed. Paths that only hold a Selector (residential
// rotation, the server's group selection) get the close path by being handed
// one of these.
type Selecting struct {
	Closer   *Closer
	Selector Selector
	// Now answers the member a group is on now.
	Now    func(ctx context.Context, group string) (string, error)
	Reason string
}

// SelectProxy selects member and closes what the group left. A group whose
// current member cannot be read still switches; nothing is closed then,
// since matching by group name alone would close the new member's
// connections too.
func (s Selecting) SelectProxy(ctx context.Context, group, member string) error {
	previous, readErr := s.Now(ctx, group)
	if err := s.Selector.SelectProxy(ctx, group, member); err != nil {
		return err
	}
	if readErr == nil {
		s.Closer.AfterSwitch(ctx, Switch{Group: group, Previous: previous, Next: member, Reason: s.Reason})
	}
	return nil
}

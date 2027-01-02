package switchclose

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"time"
)

// Conn is one live data plane connection as the close path needs it.
type Conn struct {
	ID     string
	Chains []string // exit first, outermost group last (Mihomo order)
	// DestinationPort is 0 when the data plane reported none.
	DestinationPort int
	Network         string
	Upload          int64
	Download        int64
	Start           time.Time
}

// Controller is what the close path needs from the data plane.
type Controller interface {
	Connections(ctx context.Context) ([]Conn, error)
	// CloseConnection closes one connection; one already gone is no error.
	CloseConnection(ctx context.Context, id string) error
	// MemberAlive answers whether a proxy or group still gets through; an
	// error means the data plane could not tell.
	MemberAlive(ctx context.Context, name string) (bool, error)
}

// Reasons a switch happened; they only reach the log.
const (
	ReasonUser        = "user"
	ReasonAutoPick    = "autopick"
	ReasonRestore     = "restore"
	ReasonResidential = "residential"
	ReasonAuto        = "auto" // a url-test / fallback group moved on its own
	ReasonRemoved     = "removed"
)

// Switch is one exit change: Group now uses Next instead of Previous. An
// empty Previous (the data plane answered none) matches every connection
// through Group, as before #254.
type Switch struct {
	Group, Previous, Next, Reason string
}

// Result is what one close did; it never fails the switch.
type Result struct {
	Mode    Mode
	Matched int // connections still on the member left
	Closed  int
	Kept    int // long-lived connections smart mode left on a working member
	// PreviousAlive is set when smart mode had to ask.
	PreviousAlive *bool
	Err           error
}

// Policy is which connections smart mode keeps on a member that still works.
type Policy struct {
	// KeepPorts are destination ports kept whatever their age (SSH).
	KeepPorts []int
	// LongLivedAfter: a connection this old that still moves bytes is kept
	// (WebSocket, long QUIC, streaming). The table carries no per-connection
	// speed, so "still moves" is its byte count growing over SampleAfter.
	LongLivedAfter time.Duration
	SampleAfter    time.Duration
}

// DefaultPolicy keeps SSH and anything older than five minutes still moving.
func DefaultPolicy() Policy {
	return Policy{KeepPorts: []int{22}, LongLivedAfter: 5 * time.Minute, SampleAfter: time.Second}
}

const (
	// closeTimeout bounds one whole close (reads, health check, closes); it
	// runs detached from the caller's cancellation and never fails a switch.
	closeTimeout = 5 * time.Second
	// closeConcurrency bounds the closes in flight.
	closeConcurrency = 8
)

// Closer closes what a switch left behind. A nil Closer does nothing.
type Closer struct {
	controller Controller
	mode       func(context.Context) Mode
	policy     Policy
	logger     *slog.Logger
	now        func() time.Time
	sleep      func(context.Context, time.Duration) error
}

// Option configures a Closer.
type Option func(*Closer)

// WithMode reads the owner's mode on every switch; without it DefaultMode.
func WithMode(mode func(context.Context) Mode) Option {
	return func(c *Closer) { c.mode = mode }
}

// WithPolicy replaces DefaultPolicy.
func WithPolicy(policy Policy) Option { return func(c *Closer) { c.policy = policy } }

// WithLogger logs what each close did.
func WithLogger(logger *slog.Logger) Option { return func(c *Closer) { c.logger = logger } }

// WithClock replaces the wall clock and the sampling wait (tests).
func WithClock(now func() time.Time, sleep func(context.Context, time.Duration) error) Option {
	return func(c *Closer) { c.now, c.sleep = now, sleep }
}

// New returns a Closer over controller.
func New(controller Controller, options ...Option) *Closer {
	closer := &Closer{
		controller: controller, policy: DefaultPolicy(), logger: slog.Default(),
		mode: func(context.Context) Mode { return DefaultMode }, now: time.Now, sleep: sleepContext,
	}
	for _, option := range options {
		option(closer)
	}
	return closer
}

// Mode is the mode the next switch uses.
func (c *Closer) Mode(ctx context.Context) Mode {
	if c == nil {
		return ModeOff
	}
	return Resolve(c.mode(ctx), true)
}

/*
AfterSwitch closes the connections still on the member a group left: one
table read, at most one health check and one second read (smart mode, only
when long-lived candidates exist), eight closes in flight, five seconds in all.
所有换出口的路径走同一条关闭路径; smart 模式旧成员还通时保留长连接
.agents/notes/implemented/feature/2027-01-02-switch-close-paths.md
*/
func (c *Closer) AfterSwitch(ctx context.Context, change Switch) Result {
	if c == nil || change.Group == "" || (change.Next != "" && change.Previous == change.Next) {
		return Result{Mode: ModeOff}
	}
	mode := c.Mode(ctx)
	result := Result{Mode: mode}
	if mode == ModeOff {
		return result
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), closeTimeout)
	defer cancel()
	connections, err := c.controller.Connections(ctx)
	if err != nil {
		result.Err = err
		c.log(change, result)
		return result
	}
	matched := slices.DeleteFunc(connections, func(conn Conn) bool { return !chainVia(conn.Chains, change.Group, change.Previous) })
	result.Matched = len(matched)
	closing := matched
	if mode == ModeSmart {
		closing = c.smartPick(ctx, change.Previous, matched, &result)
	}
	result.Kept = len(matched) - len(closing)
	result.Closed, result.Err = c.closeAll(ctx, closing)
	c.log(change, result)
	return result
}

// CloseRemoved closes the connections whose chain names a proxy or group the
// running configuration no longer has (exists answers false): an apply
// removed their node and the data plane keeps them on it. A removed member
// cannot be switched back to, so smart mode treats it as dead.
func (c *Closer) CloseRemoved(ctx context.Context, exists func(string) bool) Result {
	if c == nil {
		return Result{Mode: ModeOff}
	}
	mode := c.Mode(ctx)
	result := Result{Mode: mode}
	if mode == ModeOff {
		return result
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), closeTimeout)
	defer cancel()
	connections, err := c.controller.Connections(ctx)
	if err != nil {
		result.Err = err
		return result
	}
	orphans := slices.DeleteFunc(connections, func(conn Conn) bool {
		return !slices.ContainsFunc(conn.Chains, func(name string) bool { return !exists(name) })
	})
	result.Matched = len(orphans)
	result.Closed, result.Err = c.closeAll(ctx, orphans)
	c.log(Switch{Reason: ReasonRemoved}, result)
	return result
}

// smartPick is what smart mode closes out of matched: everything when the
// member left is dead or nothing is long-lived, otherwise all but the
// connections to a kept port and the old ones still moving bytes.
func (c *Closer) smartPick(ctx context.Context, previous string, matched []Conn, result *Result) []Conn {
	var ports, aged []Conn
	now := c.now()
	for _, conn := range matched {
		switch {
		case conn.DestinationPort > 0 && slices.Contains(c.policy.KeepPorts, conn.DestinationPort):
			ports = append(ports, conn)
		case c.policy.LongLivedAfter > 0 && !conn.Start.IsZero() && now.Sub(conn.Start) >= c.policy.LongLivedAfter:
			aged = append(aged, conn)
		}
	}
	if len(ports) == 0 && len(aged) == 0 {
		return matched
	}
	if previous != "" {
		alive, err := c.controller.MemberAlive(ctx, previous)
		// A member the data plane cannot judge keeps its long-lived
		// connections: closing is the step that cannot be undone.
		alive = alive || err != nil
		result.PreviousAlive = &alive
		if !alive {
			return matched
		}
	}
	keep := make(map[string]bool, len(ports)+len(aged))
	for _, conn := range ports {
		keep[conn.ID] = true
	}
	for _, id := range c.stillMoving(ctx, aged) {
		keep[id] = true
	}
	return slices.DeleteFunc(slices.Clone(matched), func(conn Conn) bool { return keep[conn.ID] })
}

// stillMoving reads the table once more after SampleAfter and answers the
// connections of aged whose byte count grew; a failed read keeps none.
func (c *Closer) stillMoving(ctx context.Context, aged []Conn) []string {
	if len(aged) == 0 {
		return nil
	}
	if err := c.sleep(ctx, c.policy.SampleAfter); err != nil {
		return nil
	}
	later, err := c.controller.Connections(ctx)
	if err != nil {
		return nil
	}
	bytes := make(map[string]int64, len(later))
	for _, conn := range later {
		bytes[conn.ID] = conn.Upload + conn.Download
	}
	var moving []string
	for _, conn := range aged {
		if total, open := bytes[conn.ID]; open && total > conn.Upload+conn.Download {
			moving = append(moving, conn.ID)
		}
	}
	return moving
}

func (c *Closer) closeAll(ctx context.Context, connections []Conn) (int, error) {
	var (
		mu       sync.Mutex
		closed   int
		firstErr error
		wait     sync.WaitGroup
	)
	slots := make(chan struct{}, closeConcurrency)
	for _, conn := range connections {
		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
			wait.Wait()
			return closed, ctx.Err()
		}
		wait.Add(1)
		go func() { // bounded by slots, all joined before return
			defer wait.Done()
			defer func() { <-slots }()
			err := c.controller.CloseConnection(ctx, conn.ID)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				closed++
			case firstErr == nil:
				firstErr = err
			}
		}()
	}
	wait.Wait()
	return closed, firstErr
}

func (c *Closer) log(change Switch, result Result) {
	attrs := []any{"component", "switchclose", "reason", change.Reason, "group", change.Group,
		"previous", change.Previous, "next", change.Next, "mode", result.Mode,
		"matched", result.Matched, "closed", result.Closed, "kept", result.Kept}
	if result.PreviousAlive != nil {
		attrs = append(attrs, "previous_alive", *result.PreviousAlive)
	}
	switch {
	case result.Err != nil:
		c.logger.Warn("close connections after switch failed", append(attrs, "error", result.Err)...)
	case result.Matched > 0:
		c.logger.Info("closed connections after switch", attrs...)
	}
}

// chainVia: Mihomo orders chains from the exit outwards, so the entry just
// before group is the member the connection went through; connections made
// on the new member after the switch do not match.
func chainVia(chains []string, group, previous string) bool {
	index := slices.Index(chains, group)
	if index < 0 {
		return false
	}
	return previous == "" || (index > 0 && chains[index-1] == previous)
}

func sleepContext(ctx context.Context, wait time.Duration) error {
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

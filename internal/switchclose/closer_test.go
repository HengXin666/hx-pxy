package switchclose

import (
	"context"
	"errors"
	"slices"
	"sort"
	"sync"
	"testing"
	"time"
)

var testNow = time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)

// fakeController is a data plane connection table: Connections answers the
// first table, then (after the sampling wait) the later one when set.
type fakeController struct {
	mu       sync.Mutex
	table    []Conn
	later    []Conn
	reads    int
	closed   []string
	alive    map[string]bool
	aliveErr error
	asked    []string
	readErr  error
}

func (f *fakeController) Connections(context.Context) ([]Conn, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.readErr != nil {
		return nil, f.readErr
	}
	f.reads++
	if f.reads > 1 && f.later != nil {
		return slices.Clone(f.later), nil
	}
	return slices.Clone(f.table), nil
}

func (f *fakeController) CloseConnection(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = append(f.closed, id)
	return nil
}

func (f *fakeController) MemberAlive(_ context.Context, name string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, name)
	return f.alive[name], f.aliveErr
}

func (f *fakeController) closedIDs() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := slices.Clone(f.closed)
	sort.Strings(out)
	return out
}

func newTestCloser(controller Controller, mode Mode) *Closer {
	return New(controller, WithMode(func(context.Context) Mode { return mode }),
		WithClock(func() time.Time { return testNow }, func(context.Context, time.Duration) error { return nil }))
}

func conn(id string, port int, age time.Duration, bytes int64, chains ...string) Conn {
	return Conn{ID: id, Chains: chains, DestinationPort: port, Start: testNow.Add(-age), Download: bytes}
}

// table: on the old member A of group G: a fresh web connection, an SSH
// session, an old connection still moving, an old idle one; b1 on the new
// member B; o1 in another group.
func sampleTable() []Conn {
	return []Conn{
		conn("web", 443, time.Second, 10, "A", "G"),
		conn("ssh", 22, time.Second, 10, "A", "G"),
		conn("ws", 443, time.Hour, 100, "A", "G"),
		conn("idle", 443, time.Hour, 100, "A", "G"),
		conn("b1", 443, time.Second, 10, "B", "G"),
		conn("o1", 443, time.Hour, 10, "X", "Other"),
	}
}

func sampleLater() []Conn {
	later := sampleTable()
	later[2].Download = 200 // ws moved bytes over the sample; idle did not
	return later
}

func TestAfterSwitchModes(t *testing.T) {
	tests := []struct {
		name  string
		mode  Mode
		alive bool
		want  []string
		kept  int
	}{
		{"all closes every connection on the old member", ModeAll, true, []string{"idle", "ssh", "web", "ws"}, 0},
		{"smart keeps ssh and the moving long-lived one while the old member works", ModeSmart, true, []string{"idle", "web"}, 2},
		{"smart closes everything on a dead old member", ModeSmart, false, []string{"idle", "ssh", "web", "ws"}, 0},
		{"off closes nothing", ModeOff, true, nil, 0},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			controller := &fakeController{table: sampleTable(), later: sampleLater(), alive: map[string]bool{"A": test.alive}}
			result := newTestCloser(controller, test.mode).AfterSwitch(context.Background(), Switch{Group: "G", Previous: "A", Next: "B", Reason: ReasonUser})
			if got := controller.closedIDs(); !slices.Equal(got, test.want) {
				t.Fatalf("closed %v, want %v", got, test.want)
			}
			if result.Kept != test.kept || result.Err != nil {
				t.Fatalf("result %+v, want kept %d", result, test.kept)
			}
		})
	}
}

func TestSmartSkipsHealthCheckWithoutLongLivedConnections(t *testing.T) {
	controller := &fakeController{table: []Conn{conn("web", 443, time.Second, 1, "A", "G")}}
	newTestCloser(controller, ModeSmart).AfterSwitch(context.Background(), Switch{Group: "G", Previous: "A", Next: "B"})
	if len(controller.asked) != 0 || controller.reads != 1 {
		t.Fatalf("asked %v, reads %d: nothing long-lived needs no health check or second read", controller.asked, controller.reads)
	}
	if got := controller.closedIDs(); !slices.Equal(got, []string{"web"}) {
		t.Fatalf("closed %v", got)
	}
}

func TestSmartKeepsWhenHealthUnknown(t *testing.T) {
	controller := &fakeController{table: sampleTable(), later: sampleLater(), aliveErr: errors.New("controller down")}
	newTestCloser(controller, ModeSmart).AfterSwitch(context.Background(), Switch{Group: "G", Previous: "A", Next: "B"})
	if got := controller.closedIDs(); !slices.Equal(got, []string{"idle", "web"}) {
		t.Fatalf("closed %v: an unknown health keeps long-lived connections", got)
	}
}

func TestAfterSwitchSameMemberAndUnknownPrevious(t *testing.T) {
	controller := &fakeController{table: sampleTable()}
	closer := newTestCloser(controller, ModeAll)
	closer.AfterSwitch(context.Background(), Switch{Group: "G", Previous: "A", Next: "A"})
	if controller.reads != 0 {
		t.Fatal("selecting the member already on must not read or close anything")
	}
	closer.AfterSwitch(context.Background(), Switch{Group: "G", Next: "B"})
	if got := controller.closedIDs(); !slices.Equal(got, []string{"b1", "idle", "ssh", "web", "ws"}) {
		t.Fatalf("closed %v: an unknown previous member falls back to the group name", got)
	}
}

func TestAfterSwitchReadFailureClosesNothing(t *testing.T) {
	controller := &fakeController{readErr: errors.New("boom")}
	result := newTestCloser(controller, ModeAll).AfterSwitch(context.Background(), Switch{Group: "G", Previous: "A", Next: "B"})
	if result.Err == nil || len(controller.closed) != 0 {
		t.Fatalf("result %+v closed %v", result, controller.closed)
	}
}

func TestCloseRemoved(t *testing.T) {
	controller := &fakeController{table: []Conn{
		conn("gone", 22, time.Hour, 1, "hx-node-dead", "G"),
		conn("kept", 443, time.Hour, 1, "hx-node-live", "G"),
		conn("direct", 443, time.Hour, 1, "DIRECT"),
	}}
	exists := map[string]bool{"hx-node-live": true, "G": true, "DIRECT": true}
	closer := newTestCloser(controller, ModeSmart)
	closer.CloseRemoved(context.Background(), func(name string) bool { return exists[name] })
	if got := controller.closedIDs(); !slices.Equal(got, []string{"gone"}) {
		t.Fatalf("closed %v: only the connection on the removed node closes, SSH included", got)
	}
	controller.closed = nil
	newTestCloser(controller, ModeOff).CloseRemoved(context.Background(), func(name string) bool { return exists[name] })
	if len(controller.closed) != 0 {
		t.Fatal("off closes nothing after an apply either")
	}
}

func TestModeCompat(t *testing.T) {
	cases := []struct {
		mode   Mode
		legacy bool
		want   Mode
	}{
		{"", true, ModeSmart}, {"", false, ModeOff}, {"all", false, ModeAll}, {"OFF", true, ModeOff}, {"bogus", true, ModeSmart},
	}
	for _, c := range cases {
		if got := Resolve(c.mode, c.legacy); got != c.want {
			t.Fatalf("Resolve(%q, %v) = %q, want %q", c.mode, c.legacy, got, c.want)
		}
	}
	if _, err := ParseMode("affected"); err == nil {
		t.Fatal("unknown mode must not parse")
	}
}

type fakeSelector struct{ now map[string]string }

func (f *fakeSelector) SelectProxy(_ context.Context, group, member string) error {
	f.now[group] = member
	return nil
}

func TestSelectingClosesWhatTheGroupLeft(t *testing.T) {
	controller := &fakeController{table: sampleTable()}
	selector := &fakeSelector{now: map[string]string{"G": "A"}}
	selecting := Selecting{Closer: newTestCloser(controller, ModeAll), Selector: selector, Reason: ReasonResidential,
		Now: func(_ context.Context, group string) (string, error) { return selector.now[group], nil }}
	if err := selecting.SelectProxy(context.Background(), "G", "B"); err != nil {
		t.Fatal(err)
	}
	if got := controller.closedIDs(); !slices.Equal(got, []string{"idle", "ssh", "web", "ws"}) {
		t.Fatalf("closed %v", got)
	}
	failing := selecting
	failing.Now = func(context.Context, string) (string, error) { return "", errors.New("read failed") }
	controller.closed = nil
	if err := failing.SelectProxy(context.Background(), "G", "A"); err != nil || len(controller.closed) != 0 {
		t.Fatalf("err %v closed %v: an unreadable previous member still switches and closes nothing", err, controller.closed)
	}
}

func TestChainVia(t *testing.T) {
	cases := []struct {
		chains          []string
		group, previous string
		want            bool
	}{
		{[]string{"hk01", "G"}, "G", "hk01", true},
		{[]string{"jp02", "G"}, "G", "hk01", false},
		{[]string{"hk01", "sub", "G"}, "G", "sub", true},
		{[]string{"hk01", "sub", "G"}, "G", "hk01", false},
		{[]string{"G"}, "G", "hk01", false},
		{[]string{"G"}, "G", "", true},
		{[]string{"hk01", "H"}, "G", "", false},
		{nil, "G", "", false},
	}
	for _, test := range cases {
		if got := chainVia(test.chains, test.group, test.previous); got != test.want {
			t.Errorf("chainVia(%v, %q, %q) = %v, want %v", test.chains, test.group, test.previous, got, test.want)
		}
	}
}

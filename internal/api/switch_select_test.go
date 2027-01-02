package api

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/HengXin666/hx-pxy/internal/dataplane/mihomo"
	"github.com/HengXin666/hx-pxy/internal/switchclose"
)

// selectDataPlane is a server data plane with one select group and a
// connection table the switch close path reads.
type selectDataPlane struct {
	systemInfoDataPlane
	now    map[string]string
	table  []switchclose.Conn
	closed []string
}

func (d *selectDataPlane) SelectProxy(_ context.Context, group, member string) error {
	d.now[group] = member
	return nil
}
func (d *selectDataPlane) ReadGroup(_ context.Context, group string) (mihomo.GroupSelection, error) {
	return mihomo.GroupSelection{Name: group, Type: "Selector", Selectable: true, Now: d.now[group]}, nil
}
func (d *selectDataPlane) Connections(context.Context) ([]switchclose.Conn, error) {
	return slices.Clone(d.table), nil
}
func (d *selectDataPlane) CloseConnection(_ context.Context, id string) error {
	d.closed = append(d.closed, id)
	return nil
}
func (d *selectDataPlane) MemberAlive(context.Context, string) (bool, error) { return true, nil }

// The server profile's group selection takes the same close path as the
// client: connections on the member left close, the new member's stay, and
// smart mode keeps SSH while the old member still works.
func TestServerGroupSelectionClosesWhatItLeft(t *testing.T) {
	dataplane := &selectDataPlane{now: map[string]string{"出口": "hk"}, table: []switchclose.Conn{
		{ID: "web", Chains: []string{"hk", "出口"}, DestinationPort: 443, Start: time.Now()},
		{ID: "ssh", Chains: []string{"hk", "出口"}, DestinationPort: 22, Start: time.Now()},
		{ID: "new", Chains: []string{"jp", "出口"}, DestinationPort: 443, Start: time.Now()},
	}}
	server := &Server{dataplane: dataplane, switchCloser: switchclose.New(dataplane)}
	if err := server.selectWithClose(context.Background(), "出口", "jp"); err != nil {
		t.Fatal(err)
	}
	if dataplane.now["出口"] != "jp" || !slices.Equal(dataplane.closed, []string{"web"}) {
		t.Fatalf("now %q closed %v, want jp and only web", dataplane.now["出口"], dataplane.closed)
	}
	plain := &Server{dataplane: dataplane}
	dataplane.closed = nil
	if err := plain.selectWithClose(context.Background(), "出口", "hk"); err != nil || len(dataplane.closed) != 0 {
		t.Fatalf("without a closer the selection closes nothing: %v %v", err, dataplane.closed)
	}
}

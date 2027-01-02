package mihomo

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"sync"
	"time"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

// The controller calls behind closing connections on a switch and the
// diagnosis (clientprofile/diagnose.go), over the control socket.

// closeConcurrency bounds the DELETE /connections/{id} calls in flight.
const closeConcurrency = 8

// CloseConnectionsVia closes every live connection whose chain reaches group
// through previous, the member just left; with previous empty, every one
// through group. Mihomo has no bulk close by chain, so it reads the table once
// and closes the matches; one that closed meanwhile (404) still counts.
/*
切换节点后断开旧连接; 分阶段诊断慢在哪一段
.agents/notes/implemented/feature/2026-12-20-client-diagnose.md
*/
func (m *Manager) CloseConnectionsVia(ctx context.Context, group, previous string) (int, error) {
	snapshot, err := m.Connections(ctx)
	if err != nil {
		return 0, err
	}
	ids := connectionsVia(snapshot.Items, group, previous)
	if len(ids) == 0 {
		return 0, nil
	}
	var (
		mu       sync.Mutex
		closed   int
		firstErr error
		wait     sync.WaitGroup
	)
	slots := make(chan struct{}, closeConcurrency)
	for _, id := range ids {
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
			err := m.CloseConnection(ctx, id)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil, errors.Is(err, clientprofile.ErrNotFound):
				closed++
			case firstErr == nil:
				firstErr = err
			}
		}()
	}
	wait.Wait()
	return closed, firstErr
}

// connectionsVia lists the ids of the connections whose chain reaches group
// through previous. Mihomo orders chains from the exit outwards, so the entry
// just before group is the member that connection went through; connections
// made on the new member after the switch do not match.
func connectionsVia(items []clientprofile.Connection, group, previous string) []string {
	var ids []string
	for _, item := range items {
		if chainVia(item.Chains, group, previous) {
			ids = append(ids, item.ID)
		}
	}
	return ids
}

func chainVia(chains []string, group, previous string) bool {
	index := slices.Index(chains, group)
	if index < 0 {
		return false
	}
	return previous == "" || (index > 0 && chains[index-1] == previous)
}

// DNSQuery resolves host with Mihomo's own resolver (/dns/query, A and
// AAAA), the same lookup the TUN bypass keeper uses.
func (m *Manager) DNSQuery(ctx context.Context, host string) ([]string, error) {
	addrs, err := m.resolveBypassDomain(ctx, host)
	if err != nil {
		return nil, err
	}
	answers := make([]string, 0, len(addrs))
	for _, addr := range addrs {
		answers = append(answers, addr.String())
	}
	return answers, nil
}

// ControllerPing is one GET /version round trip; it answers the version.
func (m *Manager) ControllerPing(ctx context.Context) (string, error) {
	var answer struct {
		Version string `json:"version"`
	}
	if _, err := m.controllerCall(ctx, http.MethodGet, "/version", url.Values{}, 2*time.Second, &answer); err != nil {
		return "", err
	}
	return answer.Version, nil
}

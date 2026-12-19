package clientprofile

import (
	"context"
	"fmt"
	"net"
	"strconv"
)

// The fetch proxy: a hidden url-test group of every proxy (FetchGroup) and a
// loopback mixed listener that sends its traffic straight to it, bypassing the
// rules. Downloads that only need to arrive fast, whatever the user selected
// (the client's self-update, the rule providers hx-pxy adds), go through it.

// FetchGroup is the hidden group the fetch listener and hx-pxy's rule
// providers route to; the data plane compiler adds it when the profile has
// proxies, and the listener of the same name while Settings.Ports.Fetch is set.
const FetchGroup = "hx-fastest"

// FetchProxy is the answer of POST /fetch-proxy.
type FetchProxy struct {
	Address string `json:"address"`
}

// FetchProxy returns the fetch listener address, allocating a free loopback
// port and applying it the first time.
/*
国内与私有地址直连规则每天自动更新, 下载走订阅里最快的节点
.agents/notes/implemented/feature/2026-12-19-client-fresh-rules.md
*/
func (s *Service) FetchProxy(ctx context.Context) (FetchProxy, error) {
	settings, err := s.Settings(ctx)
	if err != nil {
		return FetchProxy{}, err
	}
	port := settings.Ports.Fetch
	if port == 0 {
		if port, err = freeLoopbackPort(); err != nil {
			return FetchProxy{}, err
		}
		chosen := port
		if err := s.updateSettings(ctx, nil, func(next *Settings) error {
			next.Ports.Fetch = chosen
			return nil
		}); err != nil {
			return FetchProxy{}, fmt.Errorf("enable the fetch listener: %w", err)
		}
	}
	address := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	if err := waitLoopback(ctx, address, "the fetch listener"); err != nil {
		return FetchProxy{}, err
	}
	return FetchProxy{Address: address}, nil
}

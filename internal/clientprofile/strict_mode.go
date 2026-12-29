package clientprofile

import (
	"context"
	"fmt"
)

// StrictMode closes the paths by which TUN traffic silently leaves without
// the proxy (CLIENT_API §3.9): UDP a node cannot carry falls through to
// DIRECT, IPv6 skips a TUN without an inet6 address, and the DNS upstreams
// are dialed directly. It only takes effect while TUN is on; off, the
// compiled document is exactly the one without it.
type StrictMode struct {
	Enabled bool `json:"enabled"`
	// IPv6 is what strict mode does with IPv6: IPv6Block (default) captures
	// it in the TUN and rejects it, IPv6Proxy captures it and lets the rules
	// send it on like IPv4.
	IPv6 IPv6Policy `json:"ipv6"`
}

type IPv6Policy string

const (
	IPv6Block IPv6Policy = "block"
	IPv6Proxy IPv6Policy = "proxy"
)

// Active reports a strict mode that changes the document: switched on, with
// the TUN on.
func (m StrictMode) Active(tun bool) bool { return m.Enabled && tun }

// ParseStrictMode validates a strict mode from outside; an empty IPv6 policy
// is IPv6Block.
func ParseStrictMode(raw StrictMode) (StrictMode, error) {
	switch raw.IPv6 {
	case "":
		raw.IPv6 = IPv6Block
	case IPv6Block, IPv6Proxy:
	default:
		return StrictMode{}, fmt.Errorf("%w: ipv6 must be block or proxy", ErrInvalid)
	}
	return raw, nil
}

// SetStrictMode replaces the strict mode; it applies at once when TUN is on.
/*
严格模式: TUN 下 UDP 兜底拒绝, IPv6 进 TUN, DNS 全劫持并按规则出站; 关时文档不变
.agents/notes/implemented/feature/2026-12-29-client-leak-check-strict-mode.md
*/
func (s *Service) SetStrictMode(ctx context.Context, raw StrictMode, expected *uint64) error {
	mode, err := ParseStrictMode(raw)
	if err != nil {
		return err
	}
	return s.updateSettings(ctx, expected, func(settings *Settings) error {
		settings.StrictMode = mode
		return nil
	})
}

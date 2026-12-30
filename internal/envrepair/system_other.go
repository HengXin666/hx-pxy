//go:build !linux

package envrepair

import "context"

// NewSystem is nil off Linux: the repairs are Linux ones.
func NewSystem(ProxyStores, func(ctx context.Context) Daemon) System { return nil }

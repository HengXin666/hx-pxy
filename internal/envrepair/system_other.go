//go:build !linux

package envrepair

import (
	"context"

	"github.com/HengXin666/hx-pxy/internal/sysproxy"
)

// NewSystem is nil off Linux: the repairs are Linux ones.
func NewSystem(*sysproxy.Service, func(ctx context.Context) Daemon) System { return nil }

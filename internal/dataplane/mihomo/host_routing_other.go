//go:build !linux

package mihomo

import (
	"context"
	"errors"
)

// readHostRouting has no policy routing to read off Linux; every foreign
// TUN then counts as conflicting.
func readHostRouting(context.Context) (*hostRouting, error) {
	return nil, errors.New("policy routing is read on Linux only")
}

//go:build linux

package mihomo

import (
	"golang.org/x/sys/unix"
)

func readCapabilityXattr(path string) ([]byte, error) {
	buffer := make([]byte, 64)
	size, err := unix.Getxattr(path, "security.capability", buffer)
	if err != nil {
		return nil, err
	}
	if size <= 0 {
		return nil, errNoCapability
	}
	return buffer[:size], nil
}

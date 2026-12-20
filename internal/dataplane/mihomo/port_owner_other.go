//go:build !linux

package mihomo

// portOwnershipKnown is false where socket owners cannot be read; readiness
// then falls back to dialing the port.
const portOwnershipKnown = false

func portOwnedBy(int, int) bool { return false }

func portOwner(int) (int, string) { return 0, "" }

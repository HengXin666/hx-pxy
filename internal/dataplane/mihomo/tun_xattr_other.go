//go:build !linux

package mihomo

func readCapabilityXattr(string) ([]byte, error) { return nil, errNoCapability }

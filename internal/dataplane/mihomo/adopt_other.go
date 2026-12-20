//go:build !linux

package mihomo

import "errors"

var errAdoptUnsupported = errors.New("adopting a running Mihomo needs Linux /proc and pidfd")

func processStartTime(int) (uint64, error) { return 0, errAdoptUnsupported }

func processExecutable(int) (string, bool, error) { return "", false, errAdoptUnsupported }

func findMihomoServing(string, string) (processRecord, bool, bool) {
	return processRecord{}, false, false
}

func watchExit(int, uint64) (chan error, func(), error) { return nil, nil, errAdoptUnsupported }

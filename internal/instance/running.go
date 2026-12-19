package instance

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// CheckStopped reports ErrAlreadyRunning when a control plane holds the lock
// of dataDirectory, without creating or writing anything there: it opens an
// existing lock file read-only and probes it with a shared lock. Offline
// tools (hx-pxyd adopt) use it on directories they must not modify.
/*
桌面守护进程 = 19090 上的 server 形态 hx-pxyd 加客户端层
.agents/notes/implemented/architecture/2026-12-19-client-layer-on-server.md
*/
func CheckStopped(dataDirectory string) error {
	path := filepath.Join(dataDirectory, "control-plane.lock")
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("open control-plane lock %q: %w", path, err)
	}
	defer file.Close()
	if err := unix.Flock(int(file.Fd()), unix.LOCK_SH|unix.LOCK_NB); err != nil {
		if errors.Is(err, unix.EWOULDBLOCK) || errors.Is(err, unix.EAGAIN) {
			if owner := lockOwner(file); owner != "" {
				return fmt.Errorf("%w for data directory %q (pid %s)", ErrAlreadyRunning, dataDirectory, owner)
			}
			return fmt.Errorf("%w for data directory %q", ErrAlreadyRunning, dataDirectory)
		}
		return fmt.Errorf("probe control-plane lock %q: %w", path, err)
	}
	return unix.Flock(int(file.Fd()), unix.LOCK_UN)
}

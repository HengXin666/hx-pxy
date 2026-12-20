package mihomo

import (
	"errors"
	"fmt"
	"io"
	"os"
	"time"
)

// logMaxAge rotates a quiet mihomo.log so it does not accumulate months of lines.
const logMaxAge = 24 * time.Hour

// rotateLogLocked rotates mihomo.log in place once it reaches logMaxBytes or
// logMaxAge. Mihomo writes the file itself (O_APPEND, see startLocked) and
// may outlive this hx-pxyd, so rotation is copytruncate: the tail is copied
// to mihomo.log.1 and the file is truncated under the open descriptor. Lines
// written between the copy and the truncate are lost; the active file can
// exceed the limit by what Mihomo logs between two checks (a supervisor tick,
// an Apply or a start).
func (m *Manager) rotateLogLocked() {
	if m.externalProcess {
		return
	}
	now := time.Now()
	rotated, err := rotateLog(m.logPath, m.logMaxBytes, m.logBackups, m.logRotatedAt, now)
	if err != nil {
		m.logger.Warn("rotate Mihomo log failed", "error", err)
		return
	}
	if rotated {
		m.logRotatedAt = now
	}
}

// logStartedAt approximates when the content of the log at path began: its
// last write, so a log nobody wrote to for a day rotates on the next check.
func logStartedAt(path string, now time.Time) time.Time {
	info, err := os.Stat(path)
	if err != nil || info.ModTime().After(now) {
		return now
	}
	return info.ModTime()
}

// rotateLog keeps backups files of at most maxBytes each (path.1 newest) and
// truncates path. It does nothing to an empty log or one below maxBytes that
// was rotated less than logMaxAge before now.
func rotateLog(path string, maxBytes int64, backups int, rotatedAt, now time.Time) (bool, error) {
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("stat Mihomo log: %w", err)
	}
	if info.Size() == 0 || (info.Size() < maxBytes && now.Sub(rotatedAt) < logMaxAge) {
		return false, nil
	}
	if backups > 0 {
		for index := backups - 1; index >= 1; index-- {
			source := fmt.Sprintf("%s.%d", path, index)
			destination := fmt.Sprintf("%s.%d", path, index+1)
			if err := os.Rename(source, destination); err != nil && !errors.Is(err, os.ErrNotExist) {
				return false, fmt.Errorf("rotate Mihomo log backup: %w", err)
			}
		}
		if err := copyLogTail(path, path+".1", maxBytes); err != nil {
			return false, err
		}
	}
	if err := os.Truncate(path, 0); err != nil {
		return false, fmt.Errorf("truncate Mihomo log: %w", err)
	}
	return true, nil
}

// copyLogTail writes the last maxBytes of source to destination.
func copyLogTail(source, destination string, maxBytes int64) error {
	input, err := os.Open(source)
	if err != nil {
		return fmt.Errorf("open Mihomo log for rotation: %w", err)
	}
	defer input.Close()
	info, err := input.Stat()
	if err != nil {
		return fmt.Errorf("stat Mihomo log for rotation: %w", err)
	}
	if info.Size() > maxBytes {
		if _, err := input.Seek(-maxBytes, io.SeekEnd); err != nil {
			return fmt.Errorf("seek Mihomo log tail: %w", err)
		}
	}
	tail, err := io.ReadAll(io.LimitReader(input, maxBytes))
	if err != nil {
		return fmt.Errorf("read Mihomo log tail: %w", err)
	}
	if err := writeFileAtomic(destination, tail, 0o600); err != nil {
		return fmt.Errorf("write Mihomo log backup: %w", err)
	}
	return nil
}

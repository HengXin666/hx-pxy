package mihomo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// StopOnExitMarkerName is the file whose presence makes Manager.Close stop
// Mihomo instead of leaving it for the next hx-pxyd. cmd/hx-pxyd puts it in
// the data directory, where the desktop client's tray 退出 writes it.
const StopOnExitMarkerName = "dataplane.stop-on-exit"

// processRecordName is the file next to active.yaml that names the Mihomo the
// last hx-pxyd started, so the next one can adopt it.
const processRecordName = "mihomo.pid"

// processRecord identifies one Mihomo process across hx-pxyd restarts. The
// pid alone is not enough, since pids are reused: start_time is field 22 of
// /proc/<pid>/stat, fixed for the life of the process.
type processRecord struct {
	PID       int    `json:"pid"`
	StartTime uint64 `json:"start_time"`
	// Binary is the executable the process runs, symlinks resolved.
	Binary string `json:"binary"`
	// Version is what `mihomo -v` printed for Binary; empty when unknown.
	Version string `json:"version"`
	// Config is the absolute active configuration path it was started with.
	Config string `json:"config"`
}

// WithStopOnExitMarker sets the stop-on-exit marker path; the default is
// <runtime dir>/dataplane.stop-on-exit.
func WithStopOnExitMarker(path string) ManagerOption {
	return func(manager *Manager) error {
		if path == "" {
			return errors.New("stop-on-exit marker path is required")
		}
		absolute, err := filepath.Abs(path)
		if err != nil {
			return fmt.Errorf("resolve stop-on-exit marker: %w", err)
		}
		manager.stopMarker = absolute
		return nil
	}
}

func (m *Manager) recordPath() string { return filepath.Join(m.runtimeDir, processRecordName) }

func (m *Manager) writeRecordLocked(pid int, configPath string) error {
	startTime, err := processStartTime(pid)
	if err != nil {
		return err
	}
	config, err := filepath.Abs(configPath)
	if err != nil {
		return err
	}
	record := processRecord{PID: pid, StartTime: startTime, Binary: resolvedExecutable(m.binary), Version: m.version, Config: config}
	content, err := json.Marshal(record)
	if err != nil {
		return err
	}
	return writeFileAtomic(m.recordPath(), content, 0o600)
}

func (m *Manager) removeRecordLocked() {
	if err := os.Remove(m.recordPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
		m.logger.Warn("remove Mihomo process record failed", "error", err)
	}
}

// adoptRunning takes over the Mihomo an earlier hx-pxyd left running for this
// runtime directory, so the first Apply hot-reloads it instead of starting a
// second one. Anything that does not prove to be that process is left alone
// and the Manager starts as before.
/*
无损更新: hx-pxyd 重启接管在跑的 Mihomo
.agents/notes/implemented/feature/2026-12-20-lossless-update-adopt-dataplane.md
*/
func (m *Manager) adoptRunning() {
	// The marker asks the hx-pxyd that was running when it was written to stop
	// Mihomo; one left from before this start is stale.
	_ = os.Remove(m.stopMarker)
	record, deleted, ok := m.findRunningLocked()
	if !ok {
		return
	}
	done, stopWatch, err := watchExit(record.PID, record.StartTime)
	if err != nil {
		m.logger.Warn("cannot watch the running Mihomo; leaving it alone", "pid", record.PID, "error", err)
		return
	}
	m.process = &process{pid: record.PID, origin: adopted, done: done, stopWatch: stopWatch}
	m.status.PID = record.PID
	m.status.Running = true
	m.status.State = "running"
	m.status.Adopted = true
	if m.binaryChanged(record, deleted) {
		m.drain.begin(restartBinaryUpdated, time.Now())
		m.status.PendingRestart = restartBinaryUpdated
	}
	content, err := json.Marshal(record)
	if err == nil {
		err = writeFileAtomic(m.recordPath(), content, 0o600)
	}
	if err != nil {
		m.logger.Warn("record adopted Mihomo failed", "pid", record.PID, "error", err)
	}
	m.logger.Info("adopted running Mihomo", "pid", record.PID, "pending_restart", m.status.PendingRestart)
}

// findRunningLocked returns the live Mihomo serving this runtime directory:
// the one the record names, else (a record lost to kill -9 of an older
// build) one whose command line is `-d <runtime dir> -f <active.yaml>`.
// deleted reports that its executable file was replaced since it started.
func (m *Manager) findRunningLocked() (processRecord, bool, bool) {
	content, err := os.ReadFile(m.recordPath())
	if err == nil {
		var record processRecord
		if json.Unmarshal(content, &record) == nil && record.Config == m.activePath {
			if exe, deleted, err := processExecutable(record.PID); err == nil && exe == record.Binary &&
				sameProcess(record.PID, record.StartTime) && m.controllerAnswers() {
				return record, deleted, true
			}
		}
		m.logger.Info("discarding stale Mihomo process record", "pid", record.PID)
		m.removeRecordLocked()
	}
	record, deleted, found := findMihomoServing(m.runtimeDir, m.activePath)
	if !found || !m.controllerAnswers() {
		return processRecord{}, false, false
	}
	return record, deleted, true
}

// binaryChanged reports whether the adopted Mihomo runs another binary than
// this hx-pxyd would start.
func (m *Manager) binaryChanged(record processRecord, deleted bool) bool {
	if !m.available {
		return false
	}
	return deleted || record.Binary != resolvedExecutable(m.binary) ||
		(record.Version != "" && record.Version != m.version)
}

// controllerAnswers is true when GET /version on the controller socket succeeds.
func (m *Manager) controllerAnswers() bool {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return controllerGet(ctx, m.controllerSocket, "/version", nil) == nil
}

// controllerGet is a GET on the controller socket that needs no Manager lock,
// for callers that already hold it.
func controllerGet(ctx context.Context, socketPath, path string, out any) error {
	client, transport := controllerClient(socketPath, 5*time.Second)
	defer transport.CloseIdleConnections()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://unix"+path, nil)
	if err != nil {
		return err
	}
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("Mihomo GET %s returned status %d", path, response.StatusCode)
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(response.Body, 32<<20)).Decode(out)
}

func resolvedExecutable(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	if absolute, err := filepath.Abs(path); err == nil {
		return absolute
	}
	return path
}

func sameProcess(pid int, startTime uint64) bool {
	current, err := processStartTime(pid)
	return err == nil && current == startTime
}

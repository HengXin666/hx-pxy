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
	// DrainReason and DrainSince are set while it waits to be replaced
	// (drain.go), so an hx-pxyd restart continues the drain with the time
	// already waited instead of starting it over.
	DrainReason string     `json:"drain_reason,omitempty"`
	DrainSince  *time.Time `json:"drain_since,omitempty"`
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

func (m *Manager) writeRecordLocked(pid int, startTime uint64, configPath string) error {
	if startTime == 0 {
		return fmt.Errorf("no start time for pid %d", pid)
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
	now := time.Now()
	serving := findMihomosServing(m.runtimeDir, m.activePath)
	if record, deleted, ok := m.findRunningLocked(serving); ok {
		m.adoptLocked(record, deleted, now)
	}
	// Every other Mihomo of this runtime directory is draining and ours too
	// (#93); none is left running without an owner.
	m.reclaimDrainingLocked(serving, now)
}

func (m *Manager) adoptLocked(record processRecord, deleted bool, now time.Time) {
	done, stopWatch, err := watchExit(record.PID, record.StartTime)
	if err != nil {
		m.logger.Warn("cannot watch the running Mihomo; draining it instead", "pid", record.PID, "error", err)
		return
	}
	m.process = &process{pid: record.PID, startTime: record.StartTime, origin: adopted, done: done, stopWatch: stopWatch}
	m.status.PID = record.PID
	m.status.Running = true
	m.status.State = "running"
	m.status.Adopted = true
	// A drain the record carries began under an earlier hx-pxyd: it goes on
	// with the time already waited.
	previous := record.DrainSince
	if record.DrainReason == "" {
		previous = nil
	}
	record.DrainReason, record.DrainSince = "", nil
	if m.binaryChanged(record, deleted) {
		since := now
		if previous != nil && !previous.After(now) {
			since = *previous
		}
		m.drain.begin(restartBinaryUpdated, since)
		m.status.PendingRestart = restartBinaryUpdated
		record.DrainReason, record.DrainSince = restartBinaryUpdated, &since
	}
	content, err := json.Marshal(record)
	if err == nil {
		err = writeFileAtomic(m.recordPath(), content, 0o600)
	}
	if err != nil {
		m.logger.Warn("record adopted Mihomo failed", "pid", record.PID, "error", err)
	}
	m.logger.Info("adopted running Mihomo", "pid", record.PID, "pending_restart", m.status.PendingRestart,
		"draining_since", m.drain.since)
}

// findRunningLocked returns the live Mihomo serving this runtime directory:
// the one the record names, else (a record lost to kill -9 of an older
// build) the newest one whose command line is `-d <runtime dir> -f
// <active.yaml>`, since the controller socket is the last one bound.
// deleted reports that its executable file was replaced since it started.
//
// A Mihomo with the setcap TUN capability is not dumpable: /proc/<pid>/exe is
// unreadable even to its own user. It is then recognised by pid, start_time
// and command line instead; before #93 such a record was discarded and a
// second Mihomo started beside the first, which nobody stopped any more.
func (m *Manager) findRunningLocked(serving []servingProcess) (processRecord, bool, bool) {
	content, err := os.ReadFile(m.recordPath())
	if err == nil {
		var record processRecord
		if json.Unmarshal(content, &record) == nil && record.Config == m.activePath &&
			processLive(record.PID, record.StartTime) {
			deleted, identified := m.recordIdentifies(record)
			if identified && m.controllerAnswers() {
				return record, deleted, true
			}
		}
		m.logger.Info("discarding stale Mihomo process record", "pid", record.PID)
		m.removeRecordLocked()
	}
	var newest *servingProcess
	for index := range serving {
		if newest == nil || serving[index].record.StartTime > newest.record.StartTime {
			newest = &serving[index]
		}
	}
	if newest == nil || !m.controllerAnswers() {
		return processRecord{}, false, false
	}
	return newest.record, newest.deleted, true
}

// recordIdentifies checks that the live process the record names still runs
// the recorded binary, or, when its executable cannot be read (not
// dumpable), that its command line serves this runtime directory.
func (m *Manager) recordIdentifies(record processRecord) (deleted, identified bool) {
	exe, deleted, err := processExecutable(record.PID)
	if err == nil {
		return deleted, exe == record.Binary
	}
	args, err := processCommandLine(record.PID)
	return false, err == nil && servesRuntime(args, m.runtimeDir, m.activePath)
}

func servesRuntime(args []string, runtimeDir, activePath string) bool {
	directory, config := "", ""
	for index := 1; index+1 < len(args); index++ {
		switch args[index] {
		case "-t":
			return false
		case "-d":
			directory = args[index+1]
		case "-f":
			config = args[index+1]
		}
	}
	return directory == runtimeDir && config == activePath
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

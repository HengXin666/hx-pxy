package mihomo

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// Issue #93: every Mihomo started from this runtime directory has an owner.
//
// Only one Mihomo is the data plane (it holds mihomo.sock, named by
// mihomo.pid). Any other one still alive is draining: an earlier hx-pxyd
// started a successor while it ran, or this hx-pxyd found it serving the
// runtime directory with nobody owning it (left by an hx-pxyd before #93,
// which could not adopt a setcap Mihomo and started a second one). Its
// controller socket is gone, so its connections cannot be counted; it serves
// what it carries until its deadline and is then stopped.
//
// The draining set lives in mihomo.draining.json next to mihomo.pid, with
// start_time against pid reuse and the deadline, so the next hx-pxyd re-owns
// it with the time left instead of forgetting it. The supervisor tick (and
// each Apply) stops the ones past their deadline; the stop-on-exit Close
// stops all of them. No goroutine is involved: liveness is read from /proc.
/*
无损更新: 每个 Mihomo 都有所有者 (#93)
docs/RELIABILITY.md §14.3
*/

const drainingRecordName = "mihomo.draining.json"

// drainingRecord is one draining Mihomo.
type drainingRecord struct {
	processRecord
	// Deadline is when it is stopped even with connections open.
	Deadline time.Time `json:"deadline"`
}

// servingProcess is a Mihomo found serving this runtime directory.
type servingProcess struct {
	record  processRecord
	deleted bool
}

// drainStopGrace is how long a draining Mihomo gets after SIGTERM before SIGKILL.
const drainStopGrace = 5 * time.Second

func (m *Manager) drainingPath() string { return filepath.Join(m.runtimeDir, drainingRecordName) }

// reclaimDrainingLocked takes ownership, at startup, of every Mihomo of this
// runtime directory other than the adopted one: the ones an earlier hx-pxyd
// recorded keep their deadline, unrecorded ones get a full drain timeout.
func (m *Manager) reclaimDrainingLocked(serving []servingProcess, now time.Time) {
	active := 0
	if m.process != nil {
		active = m.process.pid
	}
	seen := map[int]bool{active: true}
	var kept []drainingRecord
	for _, record := range m.loadDrainingLocked() {
		if seen[record.PID] || record.Config != m.activePath || !processLive(record.PID, record.StartTime) {
			continue
		}
		seen[record.PID] = true
		kept = append(kept, record)
		m.logger.Info("re-owning draining Mihomo", "pid", record.PID,
			"remaining", max(record.Deadline.Sub(now), 0).Round(time.Second).String())
	}
	for _, found := range serving {
		if seen[found.record.PID] {
			continue
		}
		seen[found.record.PID] = true
		kept = append(kept, drainingRecord{processRecord: found.record, Deadline: now.Add(m.drain.timeout)})
		m.logger.Warn("found an unowned Mihomo serving this runtime directory; draining it",
			"pid", found.record.PID, "timeout", m.drain.timeout.String())
	}
	m.draining = kept
	m.saveDrainingLocked()
	m.reapDrainingLocked(now, false)
}

// retireLocked moves the Manager's Mihomo, still alive, into the draining
// set instead of forgetting it.
func (m *Manager) retireLocked(deadline time.Time, why string) {
	item := m.process
	if item == nil || !processLive(item.pid, item.startTime) {
		return
	}
	record := processRecord{PID: item.pid, StartTime: item.startTime, Binary: resolvedExecutable(m.binary), Config: m.activePath}
	m.draining = append(m.draining, drainingRecord{processRecord: record, Deadline: deadline})
	m.saveDrainingLocked()
	m.logger.Warn("Mihomo is still alive; draining it", "pid", item.pid, "reason", why,
		"deadline", deadline.Format(time.RFC3339))
}

// reapDrainingLocked drops the draining Mihomo that exited and stops the ones
// past their deadline, or all of them when all is set.
func (m *Manager) reapDrainingLocked(now time.Time, all bool) {
	if len(m.draining) == 0 {
		return
	}
	var kept []drainingRecord
	for _, record := range m.draining {
		switch {
		case !processLive(record.PID, record.StartTime):
			m.logger.Info("draining Mihomo exited", "pid", record.PID)
		case !all && now.Before(record.Deadline):
			kept = append(kept, record)
		default:
			if err := stopProcess(record.PID, record.StartTime); err != nil {
				m.logger.Warn("stop draining Mihomo failed", "pid", record.PID, "error", err)
				kept = append(kept, record)
				continue
			}
			m.logger.Info("stopped draining Mihomo", "pid", record.PID, "deadline_passed", !now.Before(record.Deadline))
		}
	}
	if len(kept) != len(m.draining) {
		m.draining = kept
		m.saveDrainingLocked()
	}
}

func (m *Manager) loadDrainingLocked() []drainingRecord {
	content, err := os.ReadFile(m.drainingPath())
	if err != nil {
		return nil
	}
	var records []drainingRecord
	if err := json.Unmarshal(content, &records); err != nil {
		m.logger.Warn("discarding unreadable draining Mihomo record", "error", err)
		return nil
	}
	return records
}

// saveDrainingLocked writes the draining set, or removes the file when it is
// empty, and mirrors the pids into Status.
func (m *Manager) saveDrainingLocked() {
	m.status.DrainingPIDs = nil
	for _, record := range m.draining {
		m.status.DrainingPIDs = append(m.status.DrainingPIDs, record.PID)
	}
	if len(m.draining) == 0 {
		if err := os.Remove(m.drainingPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
			m.logger.Warn("remove draining Mihomo record failed", "error", err)
		}
		return
	}
	content, err := json.Marshal(m.draining)
	if err == nil {
		err = writeFileAtomic(m.drainingPath(), content, 0o600)
	}
	if err != nil {
		m.logger.Warn("record draining Mihomo failed", "error", err)
	}
}

// stopProcess ends a Mihomo that is not (or no longer) the Manager's child:
// SIGTERM, then SIGKILL after drainStopGrace. It signals only while pid is
// still the process that started at startTime.
func stopProcess(pid int, startTime uint64) error {
	for _, step := range []struct {
		signal syscall.Signal
		wait   time.Duration
	}{{syscall.SIGTERM, drainStopGrace}, {syscall.SIGKILL, 2 * time.Second}} {
		if !processLive(pid, startTime) {
			return nil
		}
		if err := syscall.Kill(pid, step.signal); err != nil && !errors.Is(err, syscall.ESRCH) {
			return err
		}
		deadline := time.Now().Add(step.wait)
		for processLive(pid, startTime) && time.Now().Before(deadline) {
			time.Sleep(50 * time.Millisecond)
		}
	}
	if processLive(pid, startTime) {
		return errors.New("still alive after SIGKILL")
	}
	return nil
}

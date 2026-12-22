package portforward

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

// stopGrace is how long a deliberately stopped ssh gets after SIGTERM
// before SIGKILL; it also bounds the wait after SIGKILL.
const stopGrace = 5 * time.Second

// processRecord names the ssh one forward runs, so the next hx-pxyd can
// adopt it (#100, as #61 does for Mihomo). The pid alone is not enough,
// since pids are reused: start_time is field 22 of /proc/<pid>/stat, and
// the command line must be exactly the recorded one.
type processRecord struct {
	ID        string   `json:"id"`
	PID       int      `json:"pid"`
	StartTime uint64   `json:"start_time"`
	Command   string   `json:"command"`
	Args      []string `json:"args"`
}

// owned: the recorded process still runs, unchanged, with the recorded
// command line; anything else is a stale record and is never signalled.
func (r processRecord) owned() bool {
	if r.PID <= 0 || !processLive(r.PID, r.StartTime) {
		return false
	}
	commandLine, err := processCommandLine(r.PID)
	return err == nil && slices.Equal(commandLine, append([]string{r.Command}, r.Args...))
}

// records is the directory of <id>.pid records and <id>.log stderr files.
// The zero value (no directory, or not Linux) turns detaching off.
type records struct{ dir string }

func (r records) enabled() bool { return adoptSupported && r.dir != "" }

// validID keeps a forward id a plain file name.
func validID(id string) bool {
	return id != "" && id != "." && id != ".." && !strings.ContainsAny(id, `/\`)
}

func (r records) recordPath(id string) string { return filepath.Join(r.dir, id+".pid") }
func (r records) logPath(id string) string    { return filepath.Join(r.dir, id+".log") }

func (r records) write(record processRecord) error {
	content, err := json.Marshal(record)
	if err != nil {
		return err
	}
	temporary, err := os.CreateTemp(r.dir, "."+record.ID+".pid.*")
	if err != nil {
		return err
	}
	_, err = temporary.Write(content)
	err = errors.Join(err, temporary.Close())
	if err == nil {
		err = os.Rename(temporary.Name(), r.recordPath(record.ID))
	}
	if err != nil {
		_ = os.Remove(temporary.Name())
	}
	return err
}

func (r records) read(id string) (processRecord, bool) {
	if !r.enabled() || !validID(id) {
		return processRecord{}, false
	}
	content, err := os.ReadFile(r.recordPath(id))
	if err != nil {
		return processRecord{}, false
	}
	var record processRecord
	if json.Unmarshal(content, &record) != nil || record.ID != id {
		return processRecord{ID: id}, true
	}
	return record, true
}

// remove drops the record, and with log also the stderr file.
func (r records) remove(id string, log bool) {
	if !r.enabled() || !validID(id) {
		return
	}
	_ = os.Remove(r.recordPath(id))
	if log {
		_ = os.Remove(r.logPath(id))
	}
}

func (r records) ids() []string {
	entries, err := os.ReadDir(r.dir)
	if err != nil {
		return nil
	}
	var ids []string
	for _, entry := range entries {
		if id, ok := strings.CutSuffix(entry.Name(), ".pid"); ok && validID(id) && !strings.HasPrefix(id, ".") {
			ids = append(ids, id)
		}
	}
	return ids
}

// sshProcess is the ssh one runner watches: a child it started, or one an
// earlier hx-pxyd started and this one adopted.
type sshProcess struct {
	pid     int
	adopted bool
	// done closes when ssh exits.
	done   <-chan struct{}
	signal func(os.Signal) error
	// release stops watching; ssh keeps running.
	release func()
	// exitLine is the last stderr line, or the exit status; read after done.
	exitLine func() string
}

// spawn starts ssh. With records on it runs detached: its own session,
// stderr on <id>.log (a file, not a pipe: ssh must keep writing after the
// daemon exits), and a record for the next hx-pxyd.
func (s *Supervisor) spawn(id string, desired spec) (*sshProcess, error) {
	args := desired.sshArguments()
	cmd := exec.Command(s.command, args...)
	detached := s.records.enabled() && validID(id)
	stderr := &tailBuffer{limit: stderrTail}
	logPath := ""
	if detached {
		logPath = s.records.logPath(id)
		if err := os.MkdirAll(s.records.dir, 0o700); err != nil {
			return nil, err
		}
		file, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			return nil, err
		}
		defer file.Close()
		cmd.Stderr = file
	} else {
		cmd.Stderr = stderr
	}
	configureProcess(cmd, detached)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	exited := make(chan struct{})
	// Owned by the process: ends when ssh exits. A detached ssh outlives the
	// runner, and this goroutine with it, until ssh or the daemon exits.
	go func() {
		_ = cmd.Wait()
		close(exited)
	}()
	process := &sshProcess{pid: cmd.Process.Pid, done: exited, signal: cmd.Process.Signal, release: func() {}}
	process.exitLine = func() string {
		line := stderr.lastLine()
		if detached {
			line = fileLastLine(logPath)
		}
		if line == "" && cmd.ProcessState != nil {
			return "ssh exited: " + cmd.ProcessState.String()
		}
		if line == "" {
			return "ssh exited"
		}
		return line
	}
	if detached {
		startTime, err := processStartTime(process.pid)
		if err == nil {
			err = s.records.write(processRecord{ID: id, PID: process.pid, StartTime: startTime, Command: s.command, Args: args})
		}
		if err != nil {
			s.logger.Warn("record port forward ssh for adoption failed", "component", "portforward",
				"forward_id", id, "pid", process.pid, "error", err)
		}
	}
	return process, nil
}

// adoptRecorded takes over the ssh an earlier hx-pxyd left for this forward
// when it runs exactly the command line this one would start. One running an
// older command line (the forward was edited while no daemon ran) is
// stopped; a record naming no live ssh of ours is dropped.
func (s *Supervisor) adoptRecorded(id string, desired spec) *sshProcess {
	record, ok := s.records.read(id)
	if !ok {
		return nil
	}
	if !record.owned() {
		s.logger.Info("discarding stale port forward record", "component", "portforward", "forward_id", id, "pid", record.PID)
		s.records.remove(id, false)
		return nil
	}
	done, signal, stop, err := watchProcess(record.PID, record.StartTime)
	if err != nil {
		s.logger.Warn("cannot watch the recorded ssh; stopping it", "component", "portforward",
			"forward_id", id, "pid", record.PID, "error", err)
		signalProcess(record.PID, record.StartTime, syscall.SIGTERM)
		s.records.remove(id, false)
		return nil
	}
	logPath := s.records.logPath(id)
	process := &sshProcess{pid: record.PID, adopted: true, done: done, signal: signal, release: stop,
		exitLine: func() string {
			if line := fileLastLine(logPath); line != "" {
				return line
			}
			return "ssh exited"
		}}
	if record.Command != s.command || !slices.Equal(record.Args, desired.sshArguments()) {
		s.logger.Info("stopping ssh started with an older command line", "component", "portforward",
			"forward_id", id, "pid", record.PID)
		stopProcess(process)
		s.records.remove(id, false)
		return nil
	}
	s.logger.Info("adopted running port forward ssh", "component", "portforward", "forward_id", id, "pid", record.PID)
	return process
}

// finish settles a runner's ssh when runOnce returns: an exited ssh loses
// its record; on daemon shutdown a detached ssh is left running with its
// record for the next hx-pxyd; any other end (disable, delete, edit,
// restart, or shutdown with the stop-on-exit marker) stops it.
func (s *Supervisor) finish(id string, r *runner, process *sshProcess) {
	select {
	case <-process.done:
		process.release()
		s.records.remove(id, false)
		return
	default:
	}
	if s.detaching(r.parent) {
		process.release()
		s.logger.Info("leaving port forward ssh running for the next hx-pxyd", "component", "portforward",
			"forward_id", id, "pid", process.pid)
		return
	}
	stopProcess(process)
	s.records.remove(id, true)
}

// detaching: the daemon is shutting down (the Run context ended) and was
// not asked to stop the data plane with it.
func (s *Supervisor) detaching(parent context.Context) bool {
	if !s.records.enabled() || parent == nil || parent.Err() == nil {
		return false
	}
	if s.stopMarker != "" {
		if _, err := os.Stat(s.stopMarker); err == nil {
			return false
		}
	}
	return true
}

// stopProcess sends SIGTERM, then SIGKILL after stopGrace, and waits a
// bounded time for the exit.
func stopProcess(process *sshProcess) {
	defer process.release()
	_ = process.signal(syscall.SIGTERM)
	select {
	case <-process.done:
		return
	case <-time.After(stopGrace):
	}
	_ = process.signal(syscall.SIGKILL)
	select {
	case <-process.done:
	case <-time.After(stopGrace):
	}
}

// sweepLocked stops the recorded ssh of every forward that is no longer
// desired (disabled or deleted while no daemon ran) and drops its files.
func (s *Supervisor) sweepLocked() {
	for _, id := range s.records.ids() {
		if _, desired := s.desired[id]; desired {
			continue
		}
		if record, ok := s.records.read(id); ok && record.owned() {
			s.logger.Info("stopping ssh of a forward that is no longer enabled", "component", "portforward",
				"forward_id", id, "pid", record.PID)
			signalProcess(record.PID, record.StartTime, syscall.SIGTERM)
		}
		s.records.remove(id, true)
	}
}

// fileLastLine is the last non-empty line of the file's last stderrTail bytes.
func fileLastLine(path string) string {
	file, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer file.Close()
	if info, err := file.Stat(); err == nil && info.Size() > stderrTail {
		_, _ = file.Seek(info.Size()-stderrTail, io.SeekStart)
	}
	buffer := &tailBuffer{limit: stderrTail}
	_, _ = io.Copy(buffer, io.LimitReader(file, stderrTail))
	return buffer.lastLine()
}

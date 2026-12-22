package mihomo

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"time"
)

// processOrigin says who started the Mihomo a Manager manages.
type processOrigin int

const (
	// ownedChild was started by this Manager; cmd.Wait feeds done.
	ownedChild processOrigin = iota
	// adopted was started by an earlier hx-pxyd; watchExit feeds done.
	adopted
)

// process is the running Mihomo. Either way it lives in its own session with
// its output on a file, so it outlives the hx-pxyd that started it.
type process struct {
	pid int
	// startTime is field 22 of /proc/<pid>/stat, against pid reuse.
	startTime uint64
	origin    processOrigin
	// done receives the exit once and is then closed.
	done chan error
	// stopWatch ends an adopted process's exit watcher; nil for an owned child.
	stopWatch func()
}

func (p *process) isAdopted() bool { return p != nil && p.origin == adopted }

func (m *Manager) startLocked(configPath string) error {
	// Callers stop the running Mihomo first. Should one still be ours, it is
	// drained, never forgotten: mihomo.pid can name only one (#93).
	if m.process != nil {
		m.retireLocked(time.Now().Add(m.drain.timeout), "replaced while running")
		m.detachLocked()
		m.drain = drainState{timeout: m.drain.timeout}
		m.status.PendingRestart = ""
	}
	if err := os.Remove(m.controllerSocket); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove stale Mihomo controller socket: %w", err)
	}
	// A retired Mihomo still serves the kept-alive controller connections.
	m.controllerHTTP.reset()
	m.rotateLogLocked()
	// A file, not a pipe: Mihomo must keep logging after hx-pxyd exits, and a
	// pipe with no reader would kill it with SIGPIPE on the next line.
	logFile, err := os.OpenFile(m.logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("open mihomo log: %w", err)
	}
	defer logFile.Close()
	command := exec.Command(m.binary, "-d", m.runtimeDir, "-f", configPath)
	command.Env = m.commandEnvironment()
	command.Stdout = logFile
	command.Stderr = logFile
	// Its own session: a signal to hx-pxyd's process group (Ctrl+C in run.sh)
	// does not reach the data plane.
	command.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := command.Start(); err != nil {
		return fmt.Errorf("start mihomo: %w", err)
	}
	item := &process{pid: command.Process.Pid, origin: ownedChild, done: make(chan error, 1)}
	item.startTime, _ = processStartTime(item.pid)
	m.logger.Info("Mihomo process started", "pid", item.pid, "config", configPath)
	m.process = item
	// 立刻记 PID, 别等 refreshProcessLocked —— 否则拉起后的日志/状态里 PID 恒为 0,
	// 排障时看不出"换了哪个进程"。
	// 只记 PID, 不动 Running/State: 那两者的判据是"端口真的在听", 由调用方
	// (Apply 的 waitReadyLocked, 看护的 markServingLocked) 判定; 这里提前置 true
	// 会让看护误以为已恢复而不再处理。
	m.status.PID = item.pid
	m.status.Adopted = false
	go func() {
		item.done <- command.Wait()
		close(item.done)
	}()
	if err := m.writeRecordLocked(item.pid, item.startTime, configPath); err != nil {
		m.logger.Warn("record Mihomo process for adoption failed", "pid", item.pid, "error", err)
	}
	return nil
}

func (m *Manager) stopLocked(ctx context.Context) error {
	m.refreshProcessLocked()
	if m.process == nil {
		m.forgetProcessLocked()
		return nil
	}
	item := m.process
	if err := syscall.Kill(item.pid, syscall.SIGTERM); err != nil {
		m.logger.Warn("Mihomo graceful stop signal failed", "pid", item.pid, "error", err)
	}
	var err error
	select {
	case <-item.done:
	case <-ctx.Done():
		m.logger.Warn("Mihomo stop timed out; sending SIGKILL", "pid", item.pid, "reason", "context")
		_ = syscall.Kill(item.pid, syscall.SIGKILL)
		<-item.done
		err = ctx.Err()
	case <-time.After(5 * time.Second):
		m.logger.Warn("Mihomo stop timed out; sending SIGKILL", "pid", item.pid, "reason", "deadline")
		_ = syscall.Kill(item.pid, syscall.SIGKILL)
		<-item.done
	}
	m.forgetProcessLocked()
	return err
}

// detachLocked leaves Mihomo running and its record in place for the next
// hx-pxyd; only this Manager's watcher goes away.
func (m *Manager) detachLocked() {
	if m.process == nil {
		return
	}
	if m.process.stopWatch != nil {
		m.process.stopWatch()
	}
	m.logger.Info("leaving Mihomo running for the next hx-pxyd", "pid", m.process.pid)
	m.process = nil
}

// forgetProcessLocked records that no Mihomo of ours runs any more. One
// still alive (its exit watch failed) is drained instead of orphaned.
func (m *Manager) forgetProcessLocked() {
	m.retireLocked(time.Now(), "forgotten while alive")
	if m.process != nil && m.process.stopWatch != nil {
		m.process.stopWatch()
	}
	m.process = nil
	m.status.Running = false
	m.status.PID = 0
	m.status.Adopted = false
	m.drain = drainState{timeout: m.drain.timeout}
	m.status.PendingRestart = ""
	m.removeRecordLocked()
}

func (m *Manager) refreshProcessLocked() {
	if m.externalProcess {
		wasRunning := m.status.Running
		m.status.Running = m.externalSocketReadyLocked()
		m.status.PID = 0
		if wasRunning && !m.status.Running {
			m.logger.Error("external Mihomo process became unavailable")
		} else if !wasRunning && m.status.Running {
			m.logger.Info("external Mihomo process became available")
		}
		if m.status.Running && m.status.State == "failed" {
			m.status.State = "running"
		}
		return
	}
	if m.process == nil {
		return
	}
	select {
	case err := <-m.process.done:
		pid := m.process.pid
		m.forgetProcessLocked()
		m.status.State = "failed"
		if err != nil {
			m.status.LastError = "mihomo exited: " + err.Error()
			m.logger.Error("Mihomo process exited unexpectedly", "pid", pid, "error", err)
		} else {
			m.status.LastError = "mihomo exited"
			m.logger.Warn("Mihomo process exited unexpectedly", "pid", pid)
		}
	default:
	}
}

func (m *Manager) isRunningLocked() bool {
	if m.externalProcess {
		return m.externalSocketReadyLocked()
	}
	return m.process != nil
}

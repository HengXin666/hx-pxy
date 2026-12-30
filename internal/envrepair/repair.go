package envrepair

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

// System is the machine as the repairer sees it; Linux has the real one
// (system_linux.go), tests a fake. Only Apply and Undo call the changing
// methods, and only for actions Executable reports.
type System interface {
	Facts(ctx context.Context) (Facts, error)
	ReadFile(path string) (content []byte, existed bool, err error)
	// WriteFile replaces path atomically; nil content removes it.
	WriteFile(path string, content []byte) error
	// ReadProxy and RestoreProxy read and write one proxy backend's keys;
	// PointProxy points it at a target, or turns it off for nil.
	ReadProxy(ctx context.Context, backend string) (map[string]string, error)
	RestoreProxy(ctx context.Context, backend string, keys map[string]string) error
	PointProxy(ctx context.Context, backend string, to *ProxyTarget) error
	DeleteRule(ctx context.Context, raw []byte) error
	AddRule(ctx context.Context, raw []byte) error
	// Terminate sends SIGTERM to pid if it still has startTime.
	Terminate(pid int, startTime uint64) error
}

// ErrPrivilege is a change the system refused for lack of permission.
var ErrPrivilege = errors.New("permission denied")

// ErrNotFound is an unknown backup id.
var ErrNotFound = errors.New("backup not found")

// Status is one action's outcome.
type Status string

const (
	StatusDone Status = "done"
	// StatusGone: the fresh plan no longer has the action.
	StatusGone Status = "gone"
	// StatusManual: root or report; nothing was run.
	StatusManual Status = "manual"
	// StatusNoPrivilege: refused for lack of permission; Manual says how.
	StatusNoPrivilege Status = "no_privilege"
	StatusFailed      Status = "failed"
)

// Result is one requested action after Apply.
type Result struct {
	ID     string `json:"id"`
	Status Status `json:"status"`
	Manual string `json:"manual,omitempty"`
	Error  string `json:"error,omitempty"`
}

// Backup is one Apply's manifest: every change made, with what was there
// before, in the order it was made.
type Backup struct {
	ID        string     `json:"id"`
	CreatedAt time.Time  `json:"createdAt"`
	Entries   []Entry    `json:"entries"`
	UndoneAt  *time.Time `json:"undoneAt,omitempty"`
}

// Entry is one change of a backup.
type Entry struct {
	Action Action `json:"action"`
	Step   Step   `json:"step"`
}

// ApplyResult is the answer of Apply. BackupID is empty when nothing changed.
type ApplyResult struct {
	BackupID string   `json:"backupId,omitempty"`
	Results  []Result `json:"results"`
}

// Repairer plans, applies and undoes. Calls are serialized.
type Repairer struct {
	system System
	dir    string
	now    func() time.Time
	mu     sync.Mutex
}

// NewRepairer keeps backups in dir (created 0700 on first Apply).
func NewRepairer(system System, dir string) (*Repairer, error) {
	if system == nil || dir == "" {
		return nil, errors.New("env repair system and backup directory are required")
	}
	return &Repairer{system: system, dir: dir, now: time.Now}, nil
}

// Plan is the preview: what Apply would do now.
func (r *Repairer) Plan(ctx context.Context) (Plan, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	facts, err := r.system.Facts(ctx)
	if err != nil {
		return Plan{}, err
	}
	return Plan{Actions: PlanFacts(facts), CheckedAt: r.now().UTC()}, nil
}

// Apply plans again and runs the requested actions that are still there,
// so only what the person saw in a preview runs. Every change is written to
// the backup before it is made, so a crash mid-way leaves an undoable
// manifest.
func (r *Repairer) Apply(ctx context.Context, ids []string) (ApplyResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	facts, err := r.system.Facts(ctx)
	if err != nil {
		return ApplyResult{}, err
	}
	planned := PlanFacts(facts)
	byID := make(map[string]Action, len(planned))
	for _, action := range planned {
		byID[action.ID] = action
	}
	backup := Backup{ID: r.newID(), CreatedAt: r.now().UTC()}
	result := ApplyResult{Results: []Result{}}
	for _, id := range ids {
		action, ok := byID[id]
		switch {
		case !ok:
			result.Results = append(result.Results, Result{ID: id, Status: StatusGone})
			continue
		case !action.Executable():
			result.Results = append(result.Results, Result{ID: id, Status: StatusManual, Manual: action.Manual})
			continue
		}
		step, err := r.capture(ctx, action.step)
		if err == nil {
			backup.Entries = append(backup.Entries, Entry{Action: action, Step: step})
			if err = r.save(backup); err == nil {
				err = r.run(ctx, step)
			}
			if err != nil {
				backup.Entries = backup.Entries[:len(backup.Entries)-1]
				if saveErr := r.save(backup); saveErr != nil {
					err = errors.Join(err, saveErr)
				}
			}
		}
		result.Results = append(result.Results, outcome(action, err))
	}
	if len(backup.Entries) > 0 {
		result.BackupID = backup.ID
	} else {
		_ = os.Remove(r.path(backup.ID))
	}
	return result, nil
}

func outcome(action Action, err error) Result {
	switch {
	case err == nil:
		return Result{ID: action.ID, Status: StatusDone}
	case errors.Is(err, ErrPrivilege):
		return Result{ID: action.ID, Status: StatusNoPrivilege, Manual: action.Manual, Error: err.Error()}
	}
	return Result{ID: action.ID, Status: StatusFailed, Error: err.Error()}
}

// capture fills the step's Before fields from the system as it is now.
func (r *Repairer) capture(ctx context.Context, step Step) (Step, error) {
	switch step.Op {
	case OpWriteFile:
		before, existed, err := r.system.ReadFile(step.Path)
		if err != nil {
			return step, err
		}
		step.Before, step.Existed = before, existed
	case OpProxyBackend:
		before, err := r.system.ReadProxy(ctx, step.Backend)
		if err != nil {
			return step, err
		}
		step.BackendBefore = before
	}
	return step, nil
}

func (r *Repairer) run(ctx context.Context, step Step) error {
	switch step.Op {
	case OpWriteFile:
		return r.system.WriteFile(step.Path, step.After)
	case OpProxyBackend:
		return r.system.PointProxy(ctx, step.Backend, step.ProxyTo)
	case OpDeleteRule:
		return r.system.DeleteRule(ctx, step.Rule)
	case OpTerminate:
		return r.system.Terminate(step.PID, step.StartTime)
	}
	return fmt.Errorf("step %q does not run", step.Op)
}

// revert writes back what capture recorded; a terminated process stays gone.
func (r *Repairer) revert(ctx context.Context, step Step) error {
	switch step.Op {
	case OpWriteFile:
		if !step.Existed {
			return r.system.WriteFile(step.Path, nil)
		}
		return r.system.WriteFile(step.Path, append([]byte{}, step.Before...))
	case OpProxyBackend:
		if step.BackendBefore == nil {
			return nil
		}
		return r.system.RestoreProxy(ctx, step.Backend, step.BackendBefore)
	case OpDesktop:
		if step.DesktopBefore == nil {
			return nil
		}
		return r.system.RestoreProxy(ctx, legacyBackend(step.DesktopBefore.Desktop), step.DesktopBefore.Values)
	case OpDeleteRule:
		return r.system.AddRule(ctx, step.Rule)
	}
	return nil
}

// Undo replays a backup's entries in reverse, once. It goes on past a failed
// entry and reports every failure; the backup is marked undone only when
// all of them were written back.
func (r *Repairer) Undo(ctx context.Context, id string) (Backup, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	backup, err := r.load(id)
	if err != nil {
		return Backup{}, err
	}
	if backup.UndoneAt != nil {
		// Replaying it again would undo whatever changed since.
		return backup, nil
	}
	var failures []error
	for _, entry := range slices.Backward(backup.Entries) {
		if err := r.revert(ctx, entry.Step); err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", entry.Action.ID, err))
		}
	}
	if len(failures) > 0 {
		return backup, errors.Join(failures...)
	}
	now := r.now().UTC()
	backup.UndoneAt = &now
	return backup, r.save(backup)
}

// Backups lists the backups, newest first.
func (r *Repairer) Backups() ([]Backup, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	entries, err := os.ReadDir(r.dir)
	if errors.Is(err, os.ErrNotExist) {
		return []Backup{}, nil
	}
	if err != nil {
		return nil, err
	}
	backups := []Backup{}
	for _, entry := range entries {
		id, ok := strings.CutSuffix(entry.Name(), ".json")
		if !ok || !validID(id) {
			continue
		}
		if backup, err := r.load(id); err == nil {
			backups = append(backups, backup)
		}
	}
	sort.Slice(backups, func(i, j int) bool { return backups[i].CreatedAt.After(backups[j].CreatedAt) })
	return backups, nil
}

func (r *Repairer) newID() string {
	random := make([]byte, 4)
	_, _ = rand.Read(random)
	return r.now().UTC().Format("20060102T150405Z") + "-" + hex.EncodeToString(random)
}

// validID keeps a request's id from naming a path outside dir.
func validID(id string) bool {
	return id != "" && !strings.ContainsAny(id, `/\.`) && len(id) <= 64
}

func (r *Repairer) path(id string) string { return filepath.Join(r.dir, id+".json") }

func (r *Repairer) load(id string) (Backup, error) {
	if !validID(id) {
		return Backup{}, ErrNotFound
	}
	raw, err := os.ReadFile(r.path(id))
	if errors.Is(err, os.ErrNotExist) {
		return Backup{}, ErrNotFound
	}
	if err != nil {
		return Backup{}, err
	}
	var backup Backup
	if err := json.Unmarshal(raw, &backup); err != nil {
		return Backup{}, fmt.Errorf("decode backup %s: %w", id, err)
	}
	return backup, nil
}

func (r *Repairer) save(backup Backup) error {
	if err := os.MkdirAll(r.dir, 0o700); err != nil {
		return err
	}
	encoded, err := json.MarshalIndent(backup, "", "  ")
	if err != nil {
		return err
	}
	temporary, err := os.CreateTemp(r.dir, ".backup-*")
	if err != nil {
		return err
	}
	defer os.Remove(temporary.Name())
	if _, err := temporary.Write(append(encoded, '\n')); err != nil {
		_ = temporary.Close()
		return err
	}
	if err := temporary.Sync(); err != nil {
		_ = temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	return os.Rename(temporary.Name(), r.path(backup.ID))
}

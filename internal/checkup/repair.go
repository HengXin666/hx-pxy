package checkup

import (
	"context"
	"errors"
	"sort"
	"sync"
)

// ErrUnknownAction is a repair no registered repairer offers.
var ErrUnknownAction = errors.New("unknown_action")

// ErrClientAction is an action the client runs itself (Offer).
var ErrClientAction = errors.New("client_action")

// Repairer fixes what one action id names. It must be bounded by ctx.
type Repairer func(context.Context) error

// Registry maps action ids to repairers. It starts empty: a check names its
// action, and is Repairable only once a repairer is registered for it, or
// the action is offered to the client (Offer).
type Registry struct {
	mu        sync.RWMutex
	repairers map[string]Repairer
	client    map[string]bool
}

func NewRegistry() *Registry {
	return &Registry{repairers: map[string]Repairer{}, client: map[string]bool{}}
}

// Offer marks action as one the client runs itself (open_envfix opens the
// environment repair preview); the daemon has nothing to run for it.
func (r *Registry) Offer(action string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.client[action] = true
}

// Register offers action; a second Register for one action replaces it.
func (r *Registry) Register(action string, repairer Repairer) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.repairers[action] = repairer
}

func (r *Registry) Has(action string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	_, ok := r.repairers[action]
	return ok || r.client[action]
}

// Actions lists the registered action ids, sorted.
func (r *Registry) Actions() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	actions := make([]string, 0, len(r.repairers)+len(r.client))
	for action := range r.repairers {
		actions = append(actions, action)
	}
	for action := range r.client {
		if _, ok := r.repairers[action]; !ok {
			actions = append(actions, action)
		}
	}
	sort.Strings(actions)
	return actions
}

func (r *Registry) get(action string) (Repairer, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	repairer, ok := r.repairers[action]
	return repairer, ok
}

// RepairResult is the answer of POST /checkup/repair: the action ran (or
// failed with Error) and Report is a fresh checkup after it.
type RepairResult struct {
	Action string `json:"action"`
	OK     bool   `json:"ok"`
	Error  string `json:"error,omitempty"`
	Report Report `json:"report"`
}

// Repair runs one registered action, then checks again.
func (s *Service) Repair(ctx context.Context, action string) (RepairResult, error) {
	repairer, ok := s.repairs.get(action)
	if !ok {
		if s.repairs.Has(action) {
			return RepairResult{}, ErrClientAction
		}
		return RepairResult{}, ErrUnknownAction
	}
	if !s.mu.TryLock() {
		return RepairResult{}, ErrBusy
	}
	defer s.mu.Unlock()
	result := RepairResult{Action: action, OK: true}
	repairCtx, cancel := context.WithTimeout(ctx, s.budget)
	err := repairer(repairCtx)
	cancel()
	if err != nil {
		result.OK, result.Error = false, Redact(err.Error(), s.homeDir)
	}
	result.Report = s.run(ctx)
	return result, nil
}

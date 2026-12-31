package listener

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/HengXin666/hx-pxy/internal/clientprofile/board"
	"github.com/HengXin666/hx-pxy/internal/store"
)

// Repin is one enabled listener whose pinned node can no longer carry traffic
// (retired by a subscription refresh, disabled, or gone), and the node it
// would move to. NewNodeID is empty when no live node shares the old node's
// region; Reason then says why.
type Repin struct {
	ListenerID   string `json:"listener_id"`
	ListenerName string `json:"listener_name"`
	OldNodeID    string `json:"old_node_id"`
	OldNodeName  string `json:"old_node_name"`
	OldState     string `json:"old_state"`
	Region       string `json:"region,omitempty"`
	NewNodeID    string `json:"new_node_id,omitempty"`
	NewNodeName  string `json:"new_node_name,omitempty"`
	Reason       string `json:"reason,omitempty"`
}

// Reasons a dead pin has no replacement.
const (
	RepinRegionUnknown = "region_unknown"
	RepinNoLiveNode    = "no_live_node_in_region"
)

// RepinPlan lists every enabled listener pinned to a node that cannot carry
// traffic, with the replacement Repin would write. It changes nothing.
func (s *Service) RepinPlan(ctx context.Context) ([]Repin, error) {
	plan, _, err := s.repinPlan(ctx)
	return plan, err
}

// Repin moves the planned listeners named by ids (every planned listener when
// ids is nil) that have a replacement onto it, with one
// data plane apply; when the apply fails every row is put back. The compiler
// never does this on its own (compiler_pinned.go): changing a pinned exit is
// the owner's decision, so this only runs when they ask for it.
/*
钉住的节点被订阅下线后, 体检说实话并给一键改钉
.agents/notes/implemented/bug-fix/2026-12-30-retired-pins-repin.md
*/
func (s *Service) Repin(ctx context.Context, ids []string) ([]Repin, error) {
	plan, records, err := s.repinPlan(ctx)
	if err != nil {
		return nil, err
	}
	plan = selectRepins(plan, ids)
	var originals, updated []store.ListenerRecord
	restore := func() error {
		for index, original := range originals {
			if _, err := s.repository.UpdateListener(ctx, original, updated[index].Version); err != nil {
				return err
			}
		}
		return nil
	}
	for _, item := range plan {
		if item.NewNodeID == "" {
			continue
		}
		record := records[item.ListenerID]
		original := record
		record.NodeID = item.NewNodeID
		record.UpdatedAt = s.now().UTC()
		written, err := s.repository.UpdateListener(ctx, record, record.Version)
		if err != nil {
			if restoreErr := restore(); restoreErr != nil {
				return nil, fmt.Errorf("repin %s: %w; restoring the earlier rows also failed: %v", item.ListenerName, mapStoreError(err), restoreErr)
			}
			return nil, fmt.Errorf("repin %s: %w", item.ListenerName, mapStoreError(err))
		}
		originals, updated = append(originals, original), append(updated, written)
	}
	if len(updated) == 0 {
		return plan, nil
	}
	if err := s.reconciler.Apply(ctx); err != nil {
		if restoreErr := restore(); restoreErr != nil {
			return nil, fmt.Errorf("%w: %v; restoring the previous pins also failed: %v", ErrApplyFailed, err, restoreErr)
		}
		return nil, fmt.Errorf("%w: %v (previous pins restored)", ErrApplyFailed, err)
	}
	return plan, nil
}

// DeleteWithheld deletes the listeners named by ids that are withheld with no
// replacement (Reason set): the pins nothing can carry, such as test listeners
// on a JP node after the last JP node left. Ids outside that set are refused
// whole, so a stale client list never deletes a listener that is working or
// could still be repinned. One data plane apply follows the deletes.
func (s *Service) DeleteWithheld(ctx context.Context, ids []string) ([]Repin, error) {
	if len(ids) == 0 {
		return nil, fmt.Errorf("%w: no listener ids", ErrInvalid)
	}
	plan, records, err := s.repinPlan(ctx)
	if err != nil {
		return nil, err
	}
	deletable := map[string]Repin{}
	for _, item := range plan {
		if item.NewNodeID == "" {
			deletable[item.ListenerID] = item
		}
	}
	targets := make([]Repin, 0, len(ids))
	for _, id := range ids {
		item, ok := deletable[id]
		if !ok {
			return nil, fmt.Errorf("%w: listener %s is not withheld without a replacement", ErrInvalid, id)
		}
		targets = append(targets, item)
	}
	rows := make([]store.ListenerRecord, len(targets))
	for index, item := range targets {
		rows[index] = records[item.ListenerID]
	}
	deleted, err := s.deleteAndApply(ctx, rows)
	return targets[:deleted], err
}

// deleteAndApply deletes the rows in order and applies once. On a failed
// delete the earlier deletes are still applied; it reports how many went.
func (s *Service) deleteAndApply(ctx context.Context, rows []store.ListenerRecord) (int, error) {
	for index, record := range rows {
		if err := s.repository.DeleteListener(ctx, record.ID, record.Version); err != nil {
			err = mapStoreError(err)
			if index > 0 {
				if applyErr := s.reconciler.Apply(ctx); applyErr != nil {
					return index, fmt.Errorf("delete %s: %w; applying the earlier deletes also failed: %v", record.Name, err, applyErr)
				}
			}
			return index, fmt.Errorf("delete %s: %w", record.Name, err)
		}
	}
	if err := s.reconciler.Apply(ctx); err != nil {
		return len(rows), fmt.Errorf("%w: %v", ErrApplyFailed, err)
	}
	return len(rows), nil
}

// selectRepins keeps the plan rows whose listener is in ids; nil keeps all.
func selectRepins(plan []Repin, ids []string) []Repin {
	if ids == nil {
		return plan
	}
	want := make(map[string]bool, len(ids))
	for _, id := range ids {
		want[id] = true
	}
	kept := plan[:0:0]
	for _, item := range plan {
		if want[item.ListenerID] {
			kept = append(kept, item)
		}
	}
	return kept
}

func (s *Service) repinPlan(ctx context.Context) ([]Repin, map[string]store.ListenerRecord, error) {
	listeners, err := s.repository.ListListeners(ctx)
	if err != nil {
		return nil, nil, err
	}
	candidates, err := s.repository.ListGroupNodeCandidates(ctx)
	if err != nil {
		return nil, nil, err
	}
	live := make(map[string]bool, len(candidates))
	for _, candidate := range candidates {
		live[candidate.ID] = true
	}
	records := map[string]store.ListenerRecord{}
	dead := map[string]store.NodeConfigRecord{}
	var stale []store.ListenerRecord
	for _, record := range listeners {
		nodeID := strings.TrimSpace(record.NodeID)
		if !record.Enabled || nodeID == "" || live[nodeID] {
			continue
		}
		if _, known := dead[nodeID]; !known {
			node, err := s.repository.GetNodeConfig(ctx, nodeID)
			switch {
			case err == nil:
			case mapStoreError(err) == ErrNotFound:
				node = store.NodeConfigRecord{ID: nodeID, LifecycleState: "missing"}
			default:
				return nil, nil, err
			}
			if node.LifecycleState != "disabled" && node.LifecycleState != "retired" && node.LifecycleState != "missing" {
				continue // alive but in no active snapshot right now: not this listener's problem to solve
			}
			dead[nodeID] = node
		}
		records[record.ID] = record
		stale = append(stale, record)
	}
	return planRepins(stale, dead, candidates, listeners), records, nil
}

// planRepins picks a replacement for each stale listener: a live node in the
// dead node's region, healthy before degraded, fastest first. Listeners that
// shared one dead node share one replacement; different dead nodes get
// different replacements while the region has unused nodes, because pinning
// distinct nodes usually means wanting distinct exits.
func planRepins(stale []store.ListenerRecord, dead map[string]store.NodeConfigRecord, candidates []store.GroupNodeCandidate, all []store.ListenerRecord) []Repin {
	byRegion := map[string][]store.GroupNodeCandidate{}
	for _, candidate := range candidates {
		if repinRank(candidate.LifecycleState) < 0 {
			continue
		}
		region := board.RegionOf(candidate.DisplayName)
		if region != "" {
			byRegion[region] = append(byRegion[region], candidate)
		}
	}
	for _, pool := range byRegion {
		sort.SliceStable(pool, func(i, j int) bool { return repinLess(pool[i], pool[j]) })
	}
	used := map[string]bool{}
	for _, record := range all {
		if record.Enabled && record.NodeID != "" {
			used[record.NodeID] = true
		}
	}
	chosen := map[string]store.GroupNodeCandidate{}
	sort.SliceStable(stale, func(i, j int) bool { return stale[i].Name < stale[j].Name })
	plan := make([]Repin, 0, len(stale))
	for _, record := range stale {
		old := dead[record.NodeID]
		item := Repin{
			ListenerID: record.ID, ListenerName: record.Name,
			OldNodeID: record.NodeID, OldNodeName: old.DisplayName, OldState: old.LifecycleState,
			Region: board.RegionOf(old.DisplayName),
		}
		pick, done := chosen[record.NodeID]
		switch {
		case done:
		case item.Region == "":
			item.Reason = RepinRegionUnknown
		case len(byRegion[item.Region]) == 0:
			item.Reason = RepinNoLiveNode
		default:
			pick = byRegion[item.Region][0]
			for _, candidate := range byRegion[item.Region] {
				if !used[candidate.ID] {
					pick = candidate
					break
				}
			}
			used[pick.ID] = true
			chosen[record.NodeID] = pick
			done = true
		}
		if done {
			item.NewNodeID, item.NewNodeName = pick.ID, pick.DisplayName
		}
		plan = append(plan, item)
	}
	return plan
}

// repinRank orders the lifecycle states a replacement may be in; -1 is a
// state no listener should be moved onto (quarantined nodes keep failing).
func repinRank(state string) int {
	switch state {
	case "healthy":
		return 0
	case "degraded":
		return 1
	default:
		return -1
	}
}

func repinLess(left, right store.GroupNodeCandidate) bool {
	if l, r := repinRank(left.LifecycleState), repinRank(right.LifecycleState); l != r {
		return l < r
	}
	switch {
	case left.LastLatencyMS == nil && right.LastLatencyMS != nil:
		return false
	case left.LastLatencyMS != nil && right.LastLatencyMS == nil:
		return true
	case left.LastLatencyMS != nil && *left.LastLatencyMS != *right.LastLatencyMS:
		return *left.LastLatencyMS < *right.LastLatencyMS
	}
	return left.ID < right.ID
}

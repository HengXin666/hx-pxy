package node

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/HengXin666/hx-pxy/internal/store"
)

// Executing a cleanup: POST cleanup-plan keeps a plan for CleanupPlanTTL;
// confirming it re-checks every entry, deletes the chosen ones at their
// source when asked and possible, then tombstones them locally.

var (
	ErrCleanupPlanNotFound = errors.New("node cleanup plan not found")
	// ErrCleanupPlanExpired also covers a plan already confirmed once.
	ErrCleanupPlanExpired   = errors.New("node cleanup plan expired or already confirmed")
	ErrCleanupNotConfirmed  = errors.New("node cleanup needs confirm: true")
	ErrCleanupUnknownEntry  = errors.New("node cleanup entry is not in the plan")
	errCleanupSourceTimeout = errors.New("source delete timed out")
)

const (
	CleanupPlanTTL = 10 * time.Minute
	// cleanupMaxPlans bounds the plans kept in memory; the oldest is dropped.
	cleanupMaxPlans = 8
	// cleanupConfirmMax bounds the entries one confirm acts on.
	cleanupConfirmMax         = 1000
	cleanupSourceConcurrency  = 4
	cleanupSourceCallTimeout  = 20 * time.Second
	cleanupSourceTotalTimeout = 90 * time.Second
)

const (
	CleanupLocalDeleted          = "deleted"
	CleanupLocalSkipReferenced   = "skipped_referenced"
	CleanupLocalSkipRecovered    = "skipped_recovered"
	CleanupLocalSkipTraffic      = "skipped_recent_traffic"
	CleanupLocalGone             = "gone"
	CleanupLocalFailed           = "failed"
	CleanupSourceNotRequested    = "not_requested"
	CleanupSourceDeleted         = "deleted"
	CleanupSourceUnsupported     = "unsupported"
	CleanupSourceFailed          = "failed"
	CleanupSourceSkippedWithNode = "skipped"
)

// CleanupConfirmRequest is the body of POST /api/v1/nodes/cleanup/{planId}/confirm.
type CleanupConfirmRequest struct {
	Confirm bool `json:"confirm"`
	// NodeIDs narrows the confirm to these plan entries; empty means every
	// entry the plan marked remove.
	NodeIDs []string `json:"node_ids"`
	// SourceDelete opts these entries in to deleting at the source as well.
	SourceDelete []string `json:"source_delete"`
}

// CleanupEntryResult says what happened to one entry, locally and at its source.
type CleanupEntryResult struct {
	NodeID       string `json:"node_id"`
	DisplayName  string `json:"display_name"`
	Local        string `json:"local"`
	Source       string `json:"source"`
	SourceKind   string `json:"source_kind"`
	SourceDetail string `json:"source_detail,omitempty"`
	Error        string `json:"error,omitempty"`
}

// CleanupResult answers a confirm.
type CleanupResult struct {
	PlanID        string               `json:"plan_id"`
	AppliedAt     time.Time            `json:"applied_at"`
	Deleted       int                  `json:"deleted"`
	Skipped       int                  `json:"skipped"`
	SourceDeleted int                  `json:"source_deleted"`
	Items         []CleanupEntryResult `json:"items"`
}

type storedCleanupPlan struct {
	plan      CleanupPlan
	expiresAt time.Time
	used      bool
}

type cleanupPlans struct {
	mu    sync.Mutex
	plans map[string]*storedCleanupPlan
}

// CreateCleanupPlan is CleanupPlan kept under a plan id for CleanupPlanTTL.
func (s *Service) CreateCleanupPlan(ctx context.Context, criteria CleanupCriteria) (CleanupPlan, error) {
	plan, err := s.CleanupPlan(ctx, criteria)
	if err != nil {
		return CleanupPlan{}, err
	}
	id, err := newCleanupPlanID()
	if err != nil {
		return CleanupPlan{}, err
	}
	expires := plan.GeneratedAt.Add(CleanupPlanTTL)
	plan.PlanID, plan.ExpiresAt = id, &expires
	s.cleanup.mu.Lock()
	defer s.cleanup.mu.Unlock()
	if s.cleanup.plans == nil {
		s.cleanup.plans = map[string]*storedCleanupPlan{}
	}
	now := s.now()
	for key, stored := range s.cleanup.plans {
		if stored.used || !now.Before(stored.expiresAt) {
			delete(s.cleanup.plans, key)
		}
	}
	for len(s.cleanup.plans) >= cleanupMaxPlans {
		oldest := ""
		for key, stored := range s.cleanup.plans {
			if oldest == "" || stored.expiresAt.Before(s.cleanup.plans[oldest].expiresAt) {
				oldest = key
			}
		}
		delete(s.cleanup.plans, oldest)
	}
	s.cleanup.plans[id] = &storedCleanupPlan{plan: plan, expiresAt: expires}
	return plan, nil
}

func newCleanupPlanID() (string, error) {
	buffer := make([]byte, 8)
	if _, err := rand.Read(buffer); err != nil {
		return "", fmt.Errorf("generate cleanup plan id: %w", err)
	}
	return "cp-" + hex.EncodeToString(buffer), nil
}

// cleanupEntry is one plan entry as the confirm re-reads it.
type cleanupEntry struct {
	item   CleanupItem
	node   SourceNode
	result CleanupEntryResult
	source bool
	target SourceTarget
}

// ConfirmCleanup applies a plan. Every entry is checked again against the
// plan's criteria: still dead, not referenced by a group or listener, no
// recent traffic. Source deletes run first (bounded, outside any transaction)
// because they need the node row; each local delete is its own transaction.
func (s *Service) ConfirmCleanup(ctx context.Context, planID string, request CleanupConfirmRequest) (CleanupResult, error) {
	if !request.Confirm {
		return CleanupResult{}, ErrCleanupNotConfirmed
	}
	plan, entries, err := s.takeCleanupEntries(planID, request)
	if err != nil {
		return CleanupResult{}, err
	}
	if err := s.recheckCleanupEntries(ctx, plan.Criteria, entries); err != nil {
		return CleanupResult{}, err
	}
	s.deleteAtSources(ctx, entries)
	result := CleanupResult{PlanID: planID, AppliedAt: s.now().UTC(), Items: make([]CleanupEntryResult, 0, len(entries))}
	for _, entry := range entries {
		if entry.result.Local == "" {
			s.tombstoneEntry(ctx, planID, entry)
		}
		switch entry.result.Local {
		case CleanupLocalDeleted:
			result.Deleted++
		default:
			result.Skipped++
		}
		if entry.result.Source == CleanupSourceDeleted {
			result.SourceDeleted++
		}
		result.Items = append(result.Items, entry.result)
	}
	return result, nil
}

// takeCleanupEntries hands a plan out once. The request is validated against
// it before it is consumed, so a typo does not burn the plan.
func (s *Service) takeCleanupEntries(planID string, request CleanupConfirmRequest) (CleanupPlan, []*cleanupEntry, error) {
	s.cleanup.mu.Lock()
	defer s.cleanup.mu.Unlock()
	stored, ok := s.cleanup.plans[planID]
	if !ok {
		return CleanupPlan{}, nil, ErrCleanupPlanNotFound
	}
	if stored.used || !s.now().Before(stored.expiresAt) {
		return CleanupPlan{}, nil, ErrCleanupPlanExpired
	}
	entries, err := selectCleanupEntries(stored.plan, request)
	if err != nil {
		return CleanupPlan{}, nil, err
	}
	stored.used = true
	return stored.plan, entries, nil
}

func selectCleanupEntries(plan CleanupPlan, request CleanupConfirmRequest) ([]*cleanupEntry, error) {
	byID := make(map[string]CleanupItem, len(plan.Items))
	for _, item := range plan.Items {
		byID[item.NodeID] = item
	}
	wanted := request.NodeIDs
	if len(wanted) == 0 {
		for _, item := range plan.Items {
			if item.Action == CleanupActionRemove {
				wanted = append(wanted, item.NodeID)
			}
		}
	}
	sourceDelete := make(map[string]bool, len(request.SourceDelete))
	for _, id := range request.SourceDelete {
		if _, ok := byID[id]; !ok {
			return nil, fmt.Errorf("%w: %s", ErrCleanupUnknownEntry, id)
		}
		sourceDelete[id] = true
	}
	seen := map[string]bool{}
	entries := make([]*cleanupEntry, 0, len(wanted))
	for _, id := range wanted {
		item, ok := byID[id]
		if !ok {
			return nil, fmt.Errorf("%w: %s", ErrCleanupUnknownEntry, id)
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		entries = append(entries, &cleanupEntry{item: item, source: sourceDelete[id], result: CleanupEntryResult{
			NodeID: item.NodeID, DisplayName: item.DisplayName,
			Source: CleanupSourceNotRequested, SourceKind: item.Source.Kind,
		}})
		if len(entries) > cleanupConfirmMax {
			return nil, fmt.Errorf("%w: at most %d entries per confirm", ErrInvalidCleanup, cleanupConfirmMax)
		}
	}
	for id := range sourceDelete {
		if !seen[id] {
			return nil, fmt.Errorf("%w: source_delete %s is not among the entries confirmed", ErrInvalidCleanup, id)
		}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].item.NodeID < entries[j].item.NodeID })
	return entries, nil
}

// recheckCleanupEntries reads every entry again; anything that changed since
// the plan is skipped rather than deleted.
func (s *Service) recheckCleanupEntries(ctx context.Context, criteria CleanupCriteria, entries []*cleanupEntry) error {
	if len(entries) == 0 {
		return nil
	}
	references := map[string][]string{}
	if s.references != nil {
		var err error
		if references, err = s.references.NodeReferences(ctx); err != nil {
			return err
		}
	}
	ids := make([]string, len(entries))
	for index, entry := range entries {
		ids[index] = entry.item.NodeID
	}
	facts, err := s.repository.NodeCleanupFacts(ctx, ids)
	if err != nil {
		return err
	}
	now := s.now().UTC()
	described := map[string]SourceTarget{}
	for _, entry := range entries {
		record, err := s.repository.GetNode(ctx, entry.item.NodeID)
		if errors.Is(err, store.ErrNotFound) {
			entry.result.Local = CleanupLocalGone
			continue
		}
		if err != nil {
			return err
		}
		fact := facts[record.ID]
		entry.node = SourceNode{NodeID: record.ID, Fingerprint: record.Fingerprint, Origin: originOrDefault(fact.Origin), OriginRef: fact.OriginRef}
		entry.target = s.describeSource(ctx, described, entry.node.Origin, fact.OriginRef)
		entry.result.SourceKind = entry.target.Kind
		switch _, dead := classifyDead(record, criteria, now); {
		case !dead:
			entry.result.Local = CleanupLocalSkipRecovered
		case len(references[record.ID]) > 0 || len(fact.ListenerIDs) > 0:
			entry.result.Local = CleanupLocalSkipReferenced
		case fact.LastUsedAt != nil && now.Sub(*fact.LastUsedAt) < CleanupQuietFor:
			entry.result.Local = CleanupLocalSkipTraffic
		}
		if entry.result.Local != "" && entry.source {
			entry.result.Source = CleanupSourceSkippedWithNode
		}
	}
	return nil
}

// deleteAtSources runs the opted-in source deletes with bounded concurrency,
// a per-call and a total deadline. Entries sharing one upstream target (the
// nodes of one worker) share one delete.
func (s *Service) deleteAtSources(ctx context.Context, entries []*cleanupEntry) {
	groups := map[string][]*cleanupEntry{}
	keys := []string{}
	for _, entry := range entries {
		if !entry.source || entry.result.Local != "" {
			continue
		}
		if !entry.target.Deletable || s.sources == nil {
			entry.result.Source = CleanupSourceUnsupported
			entry.result.SourceDetail = entry.target.Detail
			continue
		}
		key := entry.node.NodeID
		if entry.target.Ref != "" {
			key = entry.target.Kind + "\x00" + entry.target.Ref
		}
		if _, ok := groups[key]; !ok {
			keys = append(keys, key)
		}
		groups[key] = append(groups[key], entry)
	}
	if len(keys) == 0 {
		return
	}
	total, cancel := context.WithTimeout(ctx, cleanupSourceTotalTimeout)
	defer cancel()
	semaphore := make(chan struct{}, cleanupSourceConcurrency)
	var wait sync.WaitGroup
	for _, key := range keys {
		members := groups[key]
		wait.Add(1)
		go func() {
			defer wait.Done()
			select {
			case semaphore <- struct{}{}:
				defer func() { <-semaphore }()
			case <-total.Done():
				markSource(members, CleanupSourceFailed, "", errCleanupSourceTimeout.Error())
				return
			}
			call, cancelCall := context.WithTimeout(total, cleanupSourceCallTimeout)
			defer cancelCall()
			detail, err := s.sources.DeleteSource(call, members[0].node, members[0].target)
			if err != nil {
				markSource(members, CleanupSourceFailed, detail, err.Error())
				return
			}
			markSource(members, CleanupSourceDeleted, detail, "")
		}()
	}
	wait.Wait()
}

func markSource(entries []*cleanupEntry, outcome, detail, failure string) {
	for _, entry := range entries {
		entry.result.Source, entry.result.SourceDetail = outcome, detail
		if failure != "" {
			entry.result.Error = "source: " + failure
		}
	}
}

// tombstoneEntry deletes the node locally, whatever its source delete did:
// the owner confirmed the local delete, the source one is extra.
func (s *Service) tombstoneEntry(ctx context.Context, planID string, entry *cleanupEntry) {
	_, err := s.repository.TombstoneNode(ctx, entry.item.NodeID, entry.item.Reason, planID, s.now())
	switch {
	case err == nil:
		entry.result.Local = CleanupLocalDeleted
		if entry.result.Source != CleanupSourceNotRequested {
			summary := entry.result.Source
			if entry.result.SourceDetail != "" {
				summary += ": " + entry.result.SourceDetail
			}
			if recordErr := s.repository.SetNodeTombstoneSourceResult(ctx, entry.item.NodeID, summary); recordErr != nil {
				entry.result.Error = joinError(entry.result.Error, "record source result: "+recordErr.Error())
			}
		}
	case errors.Is(err, store.ErrNotFound):
		entry.result.Local = CleanupLocalGone
	case errors.Is(err, store.ErrNodeReferenced):
		entry.result.Local = CleanupLocalSkipReferenced
	default:
		entry.result.Local = CleanupLocalFailed
		entry.result.Error = joinError(entry.result.Error, err.Error())
	}
}

func joinError(existing, next string) string {
	if existing == "" {
		return next
	}
	return existing + "; " + next
}

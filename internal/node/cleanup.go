package node

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/HengXin666/hx-pxy/internal/store"
)

// The dead-node report: which nodes a cleanup would remove and why. It only
// reads; cleanup_confirm.go executes a confirmed plan.

// ErrInvalidCleanup marks cleanup criteria the API answers with 422.
var ErrInvalidCleanup = errors.New("invalid node cleanup criteria")

const (
	DefaultCleanupMinFailures = 5
	DefaultCleanupDeadFor     = 72 * time.Hour
	// cleanupPageSize is the store's page cap; cleanupMaxPages bounds one scan.
	cleanupPageSize = 1000
	cleanupMaxPages = 20
)

const (
	CleanupReasonProbeFailed = "probe_failed"
	CleanupReasonRetired     = "retired"

	CleanupActionRemove         = "remove"
	CleanupActionSkipReferenced = "skip_referenced"
	// CleanupActionSkipRecentTraffic: the usage ledger saw traffic through the
	// node within CleanupQuietFor, so it is not treated as dead.
	CleanupActionSkipRecentTraffic = "skip_recent_traffic"
)

// CleanupQuietFor is how long a node must have carried no traffic to be removed.
const CleanupQuietFor = 7 * 24 * time.Hour

// CleanupCriteria decides which nodes count as dead.
type CleanupCriteria struct {
	// MinFailures is the consecutive failed probes a node needs.
	MinFailures int `json:"min_failures"`
	// DeadFor is the grace period: a failing node must be at least this old
	// and a retired one retired at least this long.
	DeadFor time.Duration `json:"-"`
	// DeadForText is DeadFor as a Go duration string for the JSON answer.
	DeadForText string `json:"dead_for"`
}

// CleanupItem is one node a cleanup would act on.
type CleanupItem struct {
	NodeID              string     `json:"node_id"`
	DisplayName         string     `json:"display_name"`
	Protocol            string     `json:"protocol"`
	LifecycleState      string     `json:"lifecycle_state"`
	Reason              string     `json:"reason"`
	ConsecutiveFailures int        `json:"consecutive_failures"`
	LastCheckedAt       *time.Time `json:"last_checked_at,omitempty"`
	LastErrorCode       string     `json:"last_error_code,omitempty"`
	FirstSeenAt         time.Time  `json:"first_seen_at"`
	RetiredAt           *time.Time `json:"retired_at,omitempty"`
	Sources             []Source   `json:"sources"`
	// ReferencedBy lists the groups naming this node in node_ids; such a node
	// is skipped until the group is reassigned.
	ReferencedBy []string `json:"referenced_by"`
	// ReferencedByListeners lists listeners bound to this node; also skipped.
	ReferencedByListeners []string   `json:"referenced_by_listeners"`
	LastUsedAt            *time.Time `json:"last_used_at,omitempty"`
	// Origin is subscription or residential; Source says whether a confirm
	// can also delete the node where it came from.
	Origin          string       `json:"origin"`
	Source          SourceTarget `json:"source"`
	SourceDeletable bool         `json:"source_deletable"`
	Action          string       `json:"action"`
}

// CleanupPlan is the answer of GET (dry run, no plan_id) and POST (a plan to
// confirm before expires_at) /api/v1/nodes/cleanup-plan. Neither changes anything.
type CleanupPlan struct {
	DryRun      bool            `json:"dry_run"`
	PlanID      string          `json:"plan_id,omitempty"`
	ExpiresAt   *time.Time      `json:"expires_at,omitempty"`
	GeneratedAt time.Time       `json:"generated_at"`
	Criteria    CleanupCriteria `json:"criteria"`
	Scanned     int             `json:"scanned"`
	// Truncated: the inventory is larger than one bounded scan reads.
	Truncated bool          `json:"truncated"`
	Removable int           `json:"removable"`
	Items     []CleanupItem `json:"items"`
}

// ReferenceLister answers, per node id, the groups that name it explicitly.
type ReferenceLister interface {
	NodeReferences(context.Context) (map[string][]string, error)
}

// SetReferenceLister lets the report mark nodes groups still reference; it is
// set once at startup, before the API serves.
func (s *Service) SetReferenceLister(lister ReferenceLister) {
	s.references = lister
}

// NormalizeCleanupCriteria fills defaults and refuses values with no meaning.
func NormalizeCleanupCriteria(criteria CleanupCriteria) (CleanupCriteria, error) {
	if criteria.MinFailures == 0 {
		criteria.MinFailures = DefaultCleanupMinFailures
	}
	if criteria.DeadFor == 0 {
		criteria.DeadFor = DefaultCleanupDeadFor
	}
	if criteria.MinFailures < 1 || criteria.MinFailures > 1000 {
		return CleanupCriteria{}, fmt.Errorf("%w: min_failures must be 1..1000", ErrInvalidCleanup)
	}
	if criteria.DeadFor < time.Hour || criteria.DeadFor > 365*24*time.Hour {
		return CleanupCriteria{}, fmt.Errorf("%w: dead_for must be 1h..8760h", ErrInvalidCleanup)
	}
	criteria.DeadForText = criteria.DeadFor.String()
	return criteria, nil
}

/*
死节点报告: 按连续失败与宽限期判死, 被引用或近期有流量的标 skip; 执行见 cleanup_confirm.go
.agents/notes/implemented/feature/2027-01-02-node-dead-cleanup.md
*/
func (s *Service) CleanupPlan(ctx context.Context, criteria CleanupCriteria) (CleanupPlan, error) {
	criteria, err := NormalizeCleanupCriteria(criteria)
	if err != nil {
		return CleanupPlan{}, err
	}
	now := s.now().UTC()
	plan := CleanupPlan{DryRun: true, GeneratedAt: now, Criteria: criteria, Items: []CleanupItem{}}
	for page := 0; page < cleanupMaxPages; page++ {
		records, err := s.repository.ListNodes(ctx, store.NodeFilter{Limit: cleanupPageSize, Offset: page * cleanupPageSize})
		if err != nil {
			return CleanupPlan{}, err
		}
		plan.Scanned += len(records)
		for _, record := range records {
			if reason, dead := classifyDead(record, criteria, now); dead {
				plan.Items = append(plan.Items, cleanupItem(record, reason))
			}
		}
		if len(records) < cleanupPageSize {
			break
		}
		if page == cleanupMaxPages-1 {
			plan.Truncated = true
		}
	}
	if err := s.attachCleanupContext(ctx, plan.Items); err != nil {
		return CleanupPlan{}, err
	}
	sort.Slice(plan.Items, func(i, j int) bool { return plan.Items[i].NodeID < plan.Items[j].NodeID })
	for _, item := range plan.Items {
		if item.Action == CleanupActionRemove {
			plan.Removable++
		}
	}
	return plan, nil
}

// classifyDead is the rule: a disabled node is the administrator's call and
// never listed; a retired one counts once retired for the grace period; any
// other counts after MinFailures straight failures, if it is older than the
// grace period (a new node gets time before it is judged).
func classifyDead(record store.NodeRecord, criteria CleanupCriteria, now time.Time) (string, bool) {
	switch record.LifecycleState {
	case "disabled":
		return "", false
	case "retired":
		if record.RetiredAt != nil && now.Sub(*record.RetiredAt) >= criteria.DeadFor {
			return CleanupReasonRetired, true
		}
		return "", false
	}
	if record.ConsecutiveProbeFailures >= criteria.MinFailures && now.Sub(record.FirstSeenAt) >= criteria.DeadFor {
		return CleanupReasonProbeFailed, true
	}
	return "", false
}

func cleanupItem(record store.NodeRecord, reason string) CleanupItem {
	return CleanupItem{
		NodeID: record.ID, DisplayName: record.DisplayName, Protocol: record.Protocol,
		LifecycleState: record.LifecycleState, Reason: reason,
		ConsecutiveFailures: record.ConsecutiveProbeFailures, LastCheckedAt: record.LastCheckedAt,
		LastErrorCode: record.LastErrorCode, FirstSeenAt: record.FirstSeenAt, RetiredAt: record.RetiredAt,
		Sources: []Source{}, ReferencedBy: []string{}, ReferencedByListeners: []string{}, Action: CleanupActionRemove,
	}
}

// attachCleanupContext adds each item's active sources and the groups naming
// it; a referenced node is skipped.
func (s *Service) attachCleanupContext(ctx context.Context, items []CleanupItem) error {
	if len(items) == 0 {
		return nil
	}
	ids := make([]string, len(items))
	for index, item := range items {
		ids[index] = item.NodeID
	}
	sources, err := s.repository.ListActiveNodeSources(ctx, ids)
	if err != nil {
		return err
	}
	byNode := make(map[string][]Source, len(items))
	for _, record := range sources {
		byNode[record.NodeID] = append(byNode[record.NodeID], Source{
			SubscriptionID: record.SubscriptionID, SubscriptionName: record.SubscriptionName, SourceName: record.SourceName,
		})
	}
	references := map[string][]string{}
	if s.references != nil {
		if references, err = s.references.NodeReferences(ctx); err != nil {
			return err
		}
	}
	facts, err := s.repository.NodeCleanupFacts(ctx, ids)
	if err != nil {
		return err
	}
	described := map[string]SourceTarget{}
	now := s.now().UTC()
	for index := range items {
		item := &items[index]
		if found := byNode[item.NodeID]; found != nil {
			item.Sources = found
		}
		fact := facts[item.NodeID]
		item.Origin = originOrDefault(fact.Origin)
		item.Source = s.describeSource(ctx, described, item.Origin, fact.OriginRef)
		item.SourceDeletable = item.Source.Deletable
		item.LastUsedAt = fact.LastUsedAt
		item.ReferencedByListeners = append([]string{}, fact.ListenerIDs...)
		item.Action = CleanupActionRemove
		if groups := references[item.NodeID]; len(groups) > 0 {
			item.ReferencedBy = append([]string(nil), groups...)
			sort.Strings(item.ReferencedBy)
		}
		switch {
		case len(item.ReferencedBy) > 0 || len(item.ReferencedByListeners) > 0:
			item.Action = CleanupActionSkipReferenced
		case item.LastUsedAt != nil && now.Sub(*item.LastUsedAt) < CleanupQuietFor:
			item.Action = CleanupActionSkipRecentTraffic
		}
	}
	return nil
}

// ParseCleanupDeadFor reads dead_for as a Go duration or a number of hours.
func ParseCleanupDeadFor(text string) (time.Duration, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return 0, nil
	}
	if duration, err := time.ParseDuration(text); err == nil {
		return duration, nil
	}
	hours, err := strconv.Atoi(text)
	if err != nil {
		return 0, fmt.Errorf("%w: dead_for %q is not a duration", ErrInvalidCleanup, text)
	}
	return time.Duration(hours) * time.Hour, nil
}

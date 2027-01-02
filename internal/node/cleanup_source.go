package node

import (
	"context"
	"errors"
	"time"

	"github.com/HengXin666/hx-pxy/internal/store"
)

// Where a dead node came from, and whether a confirmed cleanup can delete it
// there too. The node package does not know the integrations; cmd/hx-pxyd
// wires a SourceResolver over the residential and fleet services.

const (
	OriginSubscription = "subscription"
	OriginResidential  = store.ResidentialOrigin

	// SourceKindSubscription: an airport subscription has no delete API, so
	// only the local tombstone is possible.
	SourceKindSubscription = "subscription"
	// SourceKindResidential: a residential channel whose provider has no
	// per-node delete (gateway session templates, API lists).
	SourceKindResidential = "residential"
	// SourceKindWsPxySession: an HX-CF-WsPxy session, destroyed over its control API.
	SourceKindWsPxySession = "wspxy_session"
	// SourceKindCFWorker: a fleet-deployed Cloudflare Worker, removed with
	// DeleteWorker; the fleet disables its provider and may deploy a fresh one.
	SourceKindCFWorker = "cf_worker"
)

// SourceTarget describes one node's source. Ref names the upstream thing a
// delete acts on (a provider id for a worker), never a secret.
type SourceTarget struct {
	Kind      string `json:"kind"`
	Deletable bool   `json:"deletable"`
	Ref       string `json:"ref,omitempty"`
	Detail    string `json:"detail,omitempty"`
}

// SourceNode is a node as the resolver sees it.
type SourceNode struct {
	NodeID      string
	Fingerprint string
	Origin      string
	OriginRef   string
}

// SourceResolver answers which source a node has and deletes it there.
type SourceResolver interface {
	// DescribeSource classifies one origin; it reads only.
	DescribeSource(ctx context.Context, origin, originRef string) (SourceTarget, error)
	// DeleteSource deletes the node at its source while the node row still
	// exists, and answers a one-line detail. It makes network calls and must
	// not run inside a store transaction.
	DeleteSource(ctx context.Context, node SourceNode, target SourceTarget) (string, error)
}

// SetSourceResolver lets cleanup plans mark and delete nodes at their source;
// it is set once at startup, before the API serves. Without it no source is deletable.
func (s *Service) SetSourceResolver(resolver SourceResolver) {
	s.sources = resolver
}

func originOrDefault(origin string) string {
	if origin == "" {
		return OriginSubscription
	}
	return origin
}

// describeSource classifies an origin once per plan; a lookup error leaves the
// source not deletable with the error as detail, it never fails the plan.
func (s *Service) describeSource(ctx context.Context, cache map[string]SourceTarget, origin, originRef string) SourceTarget {
	key := origin + "\x00" + originRef
	if target, ok := cache[key]; ok {
		return target
	}
	target := SourceTarget{Kind: SourceKindSubscription}
	if origin == OriginResidential {
		target = SourceTarget{Kind: SourceKindResidential}
	}
	if s.sources != nil && origin != OriginSubscription {
		described, err := s.sources.DescribeSource(ctx, origin, originRef)
		if err != nil {
			target.Detail = err.Error()
		} else {
			target = described
		}
	}
	cache[key] = target
	return target
}

// Tombstone is a node a confirmed cleanup deleted; POST .../restore undoes it.
type Tombstone struct {
	NodeID       string    `json:"node_id"`
	Fingerprint  string    `json:"fingerprint"`
	DisplayName  string    `json:"display_name"`
	Protocol     string    `json:"protocol"`
	Origin       string    `json:"origin"`
	Reason       string    `json:"reason"`
	PlanID       string    `json:"plan_id"`
	SourceResult string    `json:"source_result"`
	DeletedAt    time.Time `json:"deleted_at"`
}

// RestoreResult answers an undo. Restored is false when the source had already
// brought the node back under the same fingerprint; the tombstone is gone either way.
type RestoreResult struct {
	NodeID   string `json:"node_id"`
	Restored bool   `json:"restored"`
}

// Tombstones pages the deleted nodes, newest first.
func (s *Service) Tombstones(ctx context.Context, limit, offset int) ([]Tombstone, error) {
	records, err := s.repository.ListNodeTombstones(ctx, limit, offset)
	if err != nil {
		return nil, err
	}
	items := make([]Tombstone, 0, len(records))
	for _, record := range records {
		items = append(items, Tombstone{
			NodeID: record.NodeID, Fingerprint: record.Fingerprint, DisplayName: record.DisplayName,
			Protocol: record.Protocol, Origin: originOrDefault(record.Origin), Reason: record.Reason,
			PlanID: record.PlanID, SourceResult: record.SourceResult, DeletedAt: record.CreatedAt,
		})
	}
	return items, nil
}

// RestoreTombstone undoes one local delete. A source-side delete is not undone.
func (s *Service) RestoreTombstone(ctx context.Context, nodeID string) (RestoreResult, error) {
	restored, err := s.repository.RestoreNodeTombstone(ctx, nodeID, s.now())
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return RestoreResult{}, ErrNotFound
		}
		return RestoreResult{}, err
	}
	return RestoreResult{NodeID: nodeID, Restored: restored}, nil
}

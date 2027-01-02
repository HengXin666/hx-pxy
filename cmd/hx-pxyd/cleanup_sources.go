package main

import (
	"context"

	"github.com/HengXin666/hx-pxy/internal/fleet"
	"github.com/HengXin666/hx-pxy/internal/node"
	"github.com/HengXin666/hx-pxy/internal/residential"
)

// cleanupSources tells node cleanup where a residential node came from and
// deletes it there: an HX-CF-WsPxy session through the residential service,
// a fleet-deployed Cloudflare Worker through the fleet.
type cleanupSources struct {
	residential *residential.Service
	fleet       *fleet.Service
}

/*
死节点清理的源头删除接线: 住宅会话与 fleet CF Worker
.agents/notes/implemented/feature/2027-01-02-node-dead-cleanup.md
*/
func (c cleanupSources) DescribeSource(ctx context.Context, origin, originRef string) (node.SourceTarget, error) {
	if origin != node.OriginResidential {
		return node.SourceTarget{Kind: node.SourceKindSubscription, Detail: "subscriptions have no delete API; local tombstone only"}, nil
	}
	mode, providerID, err := c.residential.CleanupSource(ctx, originRef)
	if err != nil {
		return node.SourceTarget{}, err
	}
	switch mode {
	case residential.RotationHXCFWsPxy:
		return node.SourceTarget{Kind: node.SourceKindWsPxySession, Deletable: true, Detail: "destroys this node's HX-CF-WsPxy session"}, nil
	case residential.RotationCloudflareWorker:
		target := node.SourceTarget{Kind: node.SourceKindCFWorker, Ref: providerID, Detail: "worker not deployed by the fleet"}
		if c.fleet != nil {
			found, err := c.fleet.HasProviderWorker(ctx, providerID)
			if err != nil {
				return node.SourceTarget{}, err
			}
			if found {
				target.Deletable = true
				target.Detail = "deletes the fleet worker behind this channel (all of its nodes); the fleet may deploy a fresh one"
			}
		}
		return target, nil
	}
	return node.SourceTarget{Kind: node.SourceKindResidential, Detail: "provider has no per-node delete"}, nil
}

func (c cleanupSources) DeleteSource(ctx context.Context, item node.SourceNode, target node.SourceTarget) (string, error) {
	switch target.Kind {
	case node.SourceKindWsPxySession:
		return c.residential.DestroyNodeSession(ctx, item.OriginRef, item.Fingerprint)
	case node.SourceKindCFWorker:
		if c.fleet != nil {
			return c.fleet.DeleteProviderWorker(ctx, target.Ref)
		}
	}
	return "", residential.ErrNoPerNodeDelete
}

package main

import (
	"context"

	"github.com/HengXin666/hx-pxy/internal/checkup"
	"github.com/HengXin666/hx-pxy/internal/listener"
)

// checkupListeners is what the checkup needs of *listener.Service: the plan
// for listeners pinned to a node that went away, and carrying it out.
type checkupListeners interface {
	RepinPlan(context.Context) ([]listener.Repin, error)
	Repin(context.Context, []string) ([]listener.Repin, error)
	DeleteWithheld(context.Context, []string) ([]listener.Repin, error)
}

// pinFacts reads the repin plan as the checkup's Pins layer.
type pinFacts struct{ listeners checkupListeners }

func (p pinFacts) PinFacts(ctx context.Context) ([]checkup.PinFact, error) {
	plan, err := p.listeners.RepinPlan(ctx)
	if err != nil {
		return nil, err
	}
	facts := make([]checkup.PinFact, 0, len(plan))
	for _, item := range plan {
		node := item.OldNodeName
		if node == "" {
			node = item.OldNodeID
		}
		facts = append(facts, checkup.PinFact{Listener: item.ListenerName, Node: node, Replacement: item.NewNodeName})
	}
	return facts, nil
}

// registerPinRepairs offers repin_listeners: the owner pressing 修复 is what
// moves a pinned listener to another node; the compiler never does it alone.
/*
钉住的节点被订阅下线后, 体检说实话并给一键改钉
.agents/notes/implemented/bug-fix/2026-12-30-retired-pins-repin.md
*/
func registerPinRepairs(registry *checkup.Registry, listeners checkupListeners) {
	registry.Register(checkup.ActionRepinListeners, func(ctx context.Context) error {
		_, err := listeners.Repin(ctx, nil)
		return err
	})
}

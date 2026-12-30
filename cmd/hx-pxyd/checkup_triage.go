package main

import (
	"context"
	"errors"

	"github.com/HengXin666/hx-pxy/internal/checkup"
	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

// checkupRuntime is what rule_mode and best_node need of the client layer
// (*clientprofile.Service).
type checkupRuntime interface {
	SetMode(context.Context, clientprofile.Mode, *uint64) error
	ExplainRoute(context.Context, clientprofile.ExplainRequest) (clientprofile.RouteExplanation, error)
	BestOfGroup(context.Context, string, clientprofile.DelayRequest, *uint64) (clientprofile.BestResult, error)
}

// bestNodeTimeoutMs is the URL test per member when best_node picks one.
const bestNodeTimeoutMs = 2500

/*
一键体检: 常见故障一句话定位, 一个按钮修复
.agents/notes/implemented/feature/2026-12-30-quick-triage.md
*/
func registerTriageRepairs(registry *checkup.Registry, runtime checkupRuntime) {
	registry.Register(checkup.ActionRuleMode, func(ctx context.Context) error {
		return runtime.SetMode(ctx, clientprofile.ModeRule, nil)
	})
	registry.Register(checkup.ActionBestNode, func(ctx context.Context) error { return selectBestNode(ctx, runtime) })
}

// selectBestNode tests the group the rules pick for the probe URL and
// selects its fastest live member, the same as 测速选最快 on that group.
func selectBestNode(ctx context.Context, runtime checkupRuntime) error {
	explained, err := runtime.ExplainRoute(ctx, clientprofile.ExplainRequest{Host: checkup.ProbeURL, NoProbe: true})
	if err != nil {
		return err
	}
	group := checkup.ExitGroup(explained.Chain, explained.Exit)
	if group == "" {
		return errors.New("规则没有经过可选的代理组")
	}
	best, err := runtime.BestOfGroup(ctx, group, clientprofile.DelayRequest{URL: checkup.DelayURL, TimeoutMs: bestNodeTimeoutMs}, nil)
	if err != nil {
		return err
	}
	if best.Now == "" {
		return errors.New("「" + group + "」里没有能用的节点")
	}
	return nil
}

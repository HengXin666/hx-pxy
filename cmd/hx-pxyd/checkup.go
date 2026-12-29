package main

import (
	"github.com/HengXin666/hx-pxy/internal/api"
	"github.com/HengXin666/hx-pxy/internal/checkup"
	"github.com/HengXin666/hx-pxy/internal/dataplane/mihomo"
)

// checkupOption serves the one-click checkup (CLIENT_API §3.10) on a daemon
// with the client layer; nil without it. Its repair registry starts empty:
// environment repair (Track 6) registers its actions on it.
/*
一键诊断: 逐层查链路, 红灯给原因与修复建议
.agents/notes/implemented/feature/2026-12-29-checkup-chain.md
*/
func checkupOption(client *clientProfile, manager *mihomo.Manager, subscriptions checkup.Subscriptions, profile string) []api.Option {
	if client == nil {
		return nil
	}
	service := checkup.NewService(checkup.Sources{
		Daemon:        checkup.DaemonFacts{Version: version, Profile: profile},
		Client:        client.service,
		Dataplane:     manager,
		Subscriptions: subscriptions,
	})
	return []api.Option{api.WithCheckup(service)}
}

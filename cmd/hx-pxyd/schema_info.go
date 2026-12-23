package main

import (
	"github.com/HengXin666/hx-pxy/internal/api"
	"github.com/HengXin666/hx-pxy/internal/store"
)

/*
system/info 公布库与程序的 schema 版本, 客户端据此不替换更新的守护进程 (#111)
.agents/notes/implemented/feature/2026-12-23-client-handover.md
*/
func schemaInfo(current int, state store.SchemaState) *api.SchemaInfo {
	// state is what the store saw before migrating; current is the version
	// after it (the larger wins: a newer database is not migrated). compat_from
	// stays out until the store tracks expand/contract migrations.
	return &api.SchemaInfo{Version: max(current, state.Version), Supported: state.Supported}
}

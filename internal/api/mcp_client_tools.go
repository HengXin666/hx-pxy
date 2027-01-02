package api

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
	"github.com/HengXin666/hx-pxy/internal/dataplane/mihomo"
)

// The client tools of /api/v1/mcp: what an Agent on this machine needs to
// answer "why is this site slow, which exit does it take" and to act on it.
// Every answer is bounded (limits, cursors, truncation notes): a profile can
// hold thousands of nodes. See docs/CLIENT_API.md §8 and skills/hx-pxy.

const (
	mcpGroupsDefault      = 100
	mcpGroupsMax          = 300
	mcpMembersDefault     = 50
	mcpMembersMax         = 200
	mcpConnectionsDefault = 20
	mcpConnectionsMax     = 100
	mcpDelayTop           = 10
)

const mcpClientInstructions = "hx-pxy 是这台机器的代理控制面 (数据面是 Mihomo)。先调 status 看模式与数据面; " +
	"某个站点慢或打不开先调 explain_route {host}, 它给出命中的规则, 组链, 出口节点和新鲜测速, 以及一句话结论; " +
	"要量各段耗时再调 diagnose。标了 [写入] 的工具会改变机主的网络 (选节点, 改模式), 先说明要做什么。" +
	"不要停止或重启 Mihomo / hx-pxyd。"

func str(description string) map[string]any {
	return map[string]any{"type": "string", "description": description}
}

func integer(description string) map[string]any {
	return map[string]any{"type": "integer", "description": description}
}

/*
Agent 接入: 站点走哪条规则哪个出口, MCP 工具与发现入口
.agents/notes/implemented/feature/2026-12-22-agent-access-mcp.md
*/
func (s *Server) clientMCPTools() []mcpTool {
	revision := integer("可选: 读到的 status.revision; 不相等时拒绝写入 (revision_conflict), 不填不校验")
	return []mcpTool{
		{Name: "status", Title: "代理状态", ReadOnly: true, Call: s.mcpStatus,
			Description: "[只读] 当前模式 (rule/global/direct), TUN, 系统代理, 数据面是否在跑, 版本, 当前配置, revision。先调这个。"},
		{Name: "explain_route", Title: "站点走哪个出口", ReadOnly: true, Call: s.mcpExplainRoute,
			Description: "[只读] 解释一个域名/URL 现在怎么走: 命中的规则 (类型/内容/序号), 组链, 最终出口节点, 节点死活与新鲜延迟 (现测一次), DNS 是否 fake-ip, 外加一句中文结论 summary 与 verdict (ok/node_down/node_slow/direct/rejected/unknown)。" +
				"优先用正在进行的连接, 否则经诊断入口发一个 CONNECT 让数据面实际匹配 (不向站点发数据), 都没有时按规则表静态推断 (uncertain 标明)。约 1-8 秒。",
			Properties: map[string]any{"host": str("域名, IP, host:port 或 http(s) URL"),
				"probe": map[string]any{"type": "boolean", "description": "默认 true; false 时不探测, 只看现有连接与规则表"}},
			Required: []string{"host"}},
		{Name: "list_groups", Title: "代理组概览", ReadOnly: true, Call: s.mcpListGroups,
			Description: fmt.Sprintf("[只读] 代理组摘要: 名字, 类型, 当前选中 (now), 成员数, 存活数, 是否隐藏。不列成员 (用 group_members)。q 按名字过滤, limit 默认 %d 最多 %d。", mcpGroupsDefault, mcpGroupsMax),
			Properties:  map[string]any{"q": str("名字包含 (不分大小写)"), "limit": integer("最多返回几组")}},
		{Name: "group_members", Title: "组成员分页", ReadOnly: true, Call: s.mcpGroupMembers,
			Description: fmt.Sprintf("[只读] 一个组的成员分页: 名字, 类型, 上次延迟, 存活。q 按名字过滤, alive_only 只要存活的, sort=delay 按延迟升序 (超时排最后), limit 默认 %d 最多 %d, cursor 取上次的 next_cursor。", mcpMembersDefault, mcpMembersMax),
			Properties: map[string]any{"name": str("组名"), "q": str("成员名包含"), "limit": integer("每页条数"), "cursor": str("上一页的 next_cursor"),
				"alive_only": map[string]any{"type": "boolean"}, "sort": map[string]any{"type": "string", "enum": []string{"config", "delay"}}},
			Required: []string{"name"}},
		{Name: "select", Title: "切换节点", Call: s.mcpSelect,
			Description: "[写入: 改变机主的网络] 在 select 类型的组里选中一个成员 (节点或子组); 按 switchClose 模式断开还挂在原成员上的旧连接 (默认 smart: 原成员还通时保留 SSH 等长连接)。选择按配置持久化。",
			Properties:  map[string]any{"group": str("组名"), "node": str("要选中的成员名"), "revision": revision},
			Required:    []string{"group", "node"}},
		{Name: "set_mode", Title: "切换模式", Call: s.mcpSetMode,
			Description: "[写入: 改变机主的网络] 切换代理模式: rule (按规则), global (全部走 GLOBAL 组, 临时全局), direct (全部直连)。用完记得切回 rule。",
			Properties:  map[string]any{"mode": map[string]any{"type": "string", "enum": []string{"rule", "global", "direct"}}, "revision": revision},
			Required:    []string{"mode"}},
		{Name: "test_delay", Title: "测延迟", ReadOnly: true, Call: s.mcpTestDelay,
			Description: fmt.Sprintf("[只读, 会发起测速连接] Mihomo URL 测试。给 node 测一个节点 (组名则测它当前的出口); 给 group 测整组所有成员 (成员多时很慢, 节点上千的组慎用), 只回存活/超时计数与最快 %d 个。", mcpDelayTop),
			Properties: map[string]any{"node": str("节点或组名, 只测一个"), "group": str("组名, 测整组"),
				"url": str("测试地址, 默认 https://www.gstatic.com/generate_204"), "timeout_ms": integer("默认 5000, 最多 30000")}},
		{Name: "connections", Title: "当前连接", ReadOnly: true, Call: s.mcpConnections,
			Description: fmt.Sprintf("[只读] 当前连接, 新的在前: 主机, 目标, 进程, 规则, chains (chains[0] 是出口节点, 最后一个是规则选中的组), 速率与流量。host 按主机/目标/进程包含过滤, limit 默认 %d 最多 %d。", mcpConnectionsDefault, mcpConnectionsMax),
			Properties:  map[string]any{"host": str("主机, 目标或进程名包含"), "limit": integer("最多返回几条")}},
		{Name: "diagnose", Title: "分阶段诊断", ReadOnly: true, Call: s.mcpDiagnose,
			Description: "[只读, 会真实请求一次] 对一个 URL 分阶段量: 控制器, DNS, 本机端口, 连接, TLS, 首字节, 节点 URL 测试, 直连对比; 给出 verdict (ok/dns_slow/local_slow/node_slow/node_down/target_slow/blocked_by_rule) 与中文 summary。最多 20 秒, 同时只跑一个。第一次运行会分配诊断入口并应用一次配置。",
			Properties:  map[string]any{"url": str("要诊断的地址, 空 = https://www.google.com")}},
	}
}

// clientMCPErrorText maps the client service's errors to a code and a short
// line; known is false for an unexpected error.
func clientMCPErrorText(err error) (string, bool) {
	switch {
	case errors.Is(err, clientprofile.ErrRevisionConflict):
		return "revision_conflict: 状态已变化, 重新调 status 后再试", true
	case errors.Is(err, clientprofile.ErrNotFound):
		return "not_found: 没有这个组或节点", true
	case errors.Is(err, clientprofile.ErrProbeBusy):
		return "probe_busy: 另一个测速正在运行", true
	case errors.Is(err, clientprofile.ErrDiagnoseBusy):
		return "diagnose_busy: 另一个诊断正在运行", true
	case errors.Is(err, clientprofile.ErrDataplaneNotReady), errors.Is(err, mihomo.ErrNotRunning):
		return "dataplane_not_running: 数据面没在跑", true
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return "request_timeout: 超时或被取消", true
	case errors.Is(err, clientprofile.ErrInvalid):
		return "invalid_request: " + err.Error(), true
	}
	var compileErr *clientprofile.CompileError
	if errors.As(err, &compileErr) {
		return compileErr.Code + ": " + compileErr.Err.Error(), true
	}
	return "", false
}

func argString(arguments map[string]any, name string) string {
	value, _ := arguments[name].(string)
	return strings.TrimSpace(value)
}

// argInt reads a JSON number (or numeric string) bounded to [1, max]; absent
// or invalid is fallback.
func argInt(arguments map[string]any, name string, fallback, max int) int {
	value := fallback
	switch raw := arguments[name].(type) {
	case float64:
		value = int(raw)
	case string:
		if parsed, err := strconv.Atoi(raw); err == nil {
			value = parsed
		}
	}
	if value < 1 {
		value = fallback
	}
	if max > 0 && value > max {
		value = max
	}
	return value
}

func argBool(arguments map[string]any, name string, fallback bool) bool {
	if value, ok := arguments[name].(bool); ok {
		return value
	}
	return fallback
}

// argRevision is the optional If-Match of a write tool.
func argRevision(arguments map[string]any) (*uint64, error) {
	switch raw := arguments["revision"].(type) {
	case nil:
		return nil, nil
	case float64:
		if raw < 0 {
			return nil, errMCP("invalid_request: revision must not be negative")
		}
		value := uint64(raw)
		return &value, nil
	case string:
		if strings.TrimSpace(raw) == "" {
			return nil, nil
		}
		value, err := strconv.ParseUint(strings.TrimSpace(raw), 10, 64)
		if err != nil {
			return nil, errMCP("invalid_request: revision must be a number")
		}
		return &value, nil
	}
	return nil, errMCP("invalid_request: revision must be a number")
}

func (s *Server) mcpStatus(ctx context.Context, _ map[string]any) (any, error) {
	status, err := s.client.Status(ctx)
	if err != nil {
		return nil, err
	}
	version := ""
	if s.systemInfo != nil {
		version = s.systemInfo.Version
	}
	return map[string]any{
		"version": version, "revision": status.Revision, "mode": status.Mode, "activeProfile": status.ActiveProfile,
		"tun":         map[string]any{"enabled": status.TUN.Enabled, "active": status.TUN.Active, "available": status.TUN.Available, "reason": status.TUN.Reason, "activeReason": status.TUN.ActiveReason},
		"systemProxy": map[string]any{"enabled": status.SystemProxy.Enabled, "applied": status.SystemProxy.Applied},
		"dataplane":   map[string]any{"serving": status.Dataplane.Running, "version": status.Dataplane.Version, "lastApplyError": status.Dataplane.LastApplyError},
		"mixedPort":   status.Ports.Mixed, "closeOnSwitch": status.CloseOnSwitch, "switchClose": status.SwitchClose,
		"role": map[string]any{"current": status.Role.Current, "reason": status.Role.Reason, "summary": status.Role.Summary},
	}, nil
}

func (s *Server) mcpExplainRoute(ctx context.Context, arguments map[string]any) (any, error) {
	return s.client.ExplainRoute(ctx, clientprofile.ExplainRequest{
		Host: argString(arguments, "host"), NoProbe: !argBool(arguments, "probe", true),
	})
}

func (s *Server) mcpListGroups(ctx context.Context, arguments map[string]any) (any, error) {
	groups, err := s.client.Groups(ctx)
	if err != nil {
		return nil, err
	}
	query := strings.ToLower(argString(arguments, "q"))
	limit := argInt(arguments, "limit", mcpGroupsDefault, mcpGroupsMax)
	items := make([]map[string]any, 0, min(limit, len(groups)))
	matched := 0
	for _, group := range groups {
		if query != "" && !strings.Contains(strings.ToLower(group.Name), query) {
			continue
		}
		matched++
		if len(items) >= limit {
			continue
		}
		alive := 0
		for _, member := range group.All {
			if member.Alive {
				alive++
			}
		}
		items = append(items, map[string]any{"name": group.Name, "type": group.Type, "now": group.Now,
			"members": len(group.All), "alive": alive, "hidden": group.Hidden || group.UserHidden})
	}
	answer := map[string]any{"total": len(groups), "matched": matched, "items": items}
	if matched > len(items) {
		answer["truncated"] = fmt.Sprintf("只列了前 %d 组, 用 q 过滤或调大 limit (最多 %d)", len(items), mcpGroupsMax)
	}
	return answer, nil
}

func (s *Server) findGroup(ctx context.Context, name string) (clientprofile.Group, error) {
	if name == "" {
		return clientprofile.Group{}, errMCP("invalid_request: name is required")
	}
	groups, err := s.client.Groups(ctx)
	if err != nil {
		return clientprofile.Group{}, err
	}
	for _, group := range groups {
		if group.Name == name {
			return group, nil
		}
	}
	return clientprofile.Group{}, clientprofile.ErrNotFound
}

func (s *Server) mcpGroupMembers(ctx context.Context, arguments map[string]any) (any, error) {
	group, err := s.findGroup(ctx, argString(arguments, "name"))
	if err != nil {
		return nil, err
	}
	query := strings.ToLower(argString(arguments, "q"))
	aliveOnly := argBool(arguments, "alive_only", false)
	members := make([]clientprofile.GroupMember, 0, len(group.All))
	for _, member := range group.All {
		if (query == "" || strings.Contains(strings.ToLower(member.Name), query)) && (!aliveOnly || member.Alive) {
			members = append(members, member)
		}
	}
	if argString(arguments, "sort") == "delay" {
		sort.SliceStable(members, func(i, j int) bool { return delayKey(members[i]) < delayKey(members[j]) })
	}
	offset := 0
	if cursor := argString(arguments, "cursor"); cursor != "" {
		if offset, err = strconv.Atoi(cursor); err != nil || offset < 0 {
			return nil, errMCP("invalid_request: cursor must be a next_cursor from an earlier page")
		}
	}
	limit := argInt(arguments, "limit", mcpMembersDefault, mcpMembersMax)
	page := []clientprofile.GroupMember{}
	if offset < len(members) {
		page = members[offset:min(offset+limit, len(members))]
	}
	answer := map[string]any{"group": group.Name, "type": group.Type, "now": group.Now, "total": len(group.All), "matched": len(members), "items": page}
	if next := offset + len(page); next < len(members) {
		answer["next_cursor"] = strconv.Itoa(next)
	}
	return answer, nil
}

// delayKey sorts timeouts (0) and dead members after every measured one.
func delayKey(member clientprofile.GroupMember) int {
	if !member.Alive || member.Delay <= 0 {
		return 1 << 30
	}
	return member.Delay
}

func (s *Server) mcpSelect(ctx context.Context, arguments map[string]any) (any, error) {
	expected, err := argRevision(arguments)
	if err != nil {
		return nil, err
	}
	group, err := s.client.SelectGroup(ctx, argString(arguments, "group"), argString(arguments, "node"), expected)
	if err != nil {
		return nil, err
	}
	return map[string]any{"group": group.Name, "now": group.Now, "revision": s.client.Revision()}, nil
}

func (s *Server) mcpSetMode(ctx context.Context, arguments map[string]any) (any, error) {
	expected, err := argRevision(arguments)
	if err != nil {
		return nil, err
	}
	mode := clientprofile.Mode(argString(arguments, "mode"))
	if err := s.client.SetMode(ctx, mode, expected); err != nil {
		return nil, err
	}
	return map[string]any{"mode": mode, "revision": s.client.Revision()}, nil
}

func (s *Server) mcpTestDelay(ctx context.Context, arguments map[string]any) (any, error) {
	request := clientprofile.DelayRequest{URL: argString(arguments, "url"), TimeoutMs: argInt(arguments, "timeout_ms", 5000, 30000)}
	node, groupName := argString(arguments, "node"), argString(arguments, "group")
	switch {
	case node != "" && groupName != "":
		return nil, errMCP("invalid_request: give node or group, not both")
	case node != "":
		delay, err := s.client.ProxyDelay(ctx, node, request)
		if err != nil {
			return nil, err
		}
		return map[string]any{"node": node, "delayMs": delay, "alive": delay > 0}, nil
	case groupName != "":
		delays, err := s.client.GroupDelay(ctx, groupName, request)
		if err != nil {
			return nil, err
		}
		type entry struct {
			Name    string `json:"name"`
			DelayMs int    `json:"delayMs"`
		}
		alive := make([]entry, 0, len(delays))
		for name, delay := range delays {
			if delay > 0 {
				alive = append(alive, entry{name, delay})
			}
		}
		sort.Slice(alive, func(i, j int) bool {
			if alive[i].DelayMs != alive[j].DelayMs {
				return alive[i].DelayMs < alive[j].DelayMs
			}
			return alive[i].Name < alive[j].Name
		})
		return map[string]any{"group": groupName, "tested": len(delays), "alive": len(alive), "dead": len(delays) - len(alive),
			"fastest": alive[:min(mcpDelayTop, len(alive))]}, nil
	}
	return nil, errMCP("invalid_request: node or group is required")
}

func (s *Server) mcpConnections(ctx context.Context, arguments map[string]any) (any, error) {
	snapshot, err := s.client.Connections(ctx)
	if err != nil {
		return nil, err
	}
	filter := strings.ToLower(argString(arguments, "host"))
	limit := argInt(arguments, "limit", mcpConnectionsDefault, mcpConnectionsMax)
	matched := make([]clientprofile.Connection, 0)
	for _, item := range snapshot.Items {
		if filter == "" || strings.Contains(strings.ToLower(item.Host), filter) ||
			strings.Contains(strings.ToLower(item.Destination), filter) || strings.Contains(strings.ToLower(item.Process), filter) {
			matched = append(matched, item)
		}
	}
	sort.SliceStable(matched, func(i, j int) bool { return matched[i].Start.After(matched[j].Start) })
	items := make([]map[string]any, 0, min(limit, len(matched)))
	for _, item := range matched[:min(limit, len(matched))] {
		items = append(items, map[string]any{
			"host": item.Host, "destination": item.Destination, "network": item.Network, "process": item.Process,
			"rule": item.Rule, "rulePayload": item.RulePayload, "chains": item.Chains, "inbound": item.Inbound,
			"upSpeed": item.UpSpeed, "downSpeed": item.DownSpeed, "upload": item.Upload, "download": item.Download, "start": item.Start,
		})
	}
	answer := map[string]any{"total": len(snapshot.Items), "matched": len(matched), "items": items}
	if len(matched) > len(items) {
		answer["truncated"] = fmt.Sprintf("只列了最新的 %d 条, 用 host 过滤或调大 limit (最多 %d)", len(items), mcpConnectionsMax)
	}
	return answer, nil
}

func (s *Server) mcpDiagnose(ctx context.Context, arguments map[string]any) (any, error) {
	return s.client.Diagnose(ctx, clientprofile.DiagnoseRequest{URL: argString(arguments, "url")})
}

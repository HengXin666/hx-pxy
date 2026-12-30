package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"text/tabwriter"
	"time"

	"github.com/HengXin666/hx-pxy/internal/api"
	"github.com/HengXin666/hx-pxy/internal/clientprofile"
	"github.com/HengXin666/hx-pxy/internal/config"
	"github.com/HengXin666/hx-pxy/internal/dataplane/mihomo"
	"github.com/HengXin666/hx-pxy/internal/envrepair"
	"github.com/HengXin666/hx-pxy/internal/sysproxy"
)

// envRepairWiring is what the environment repair needs from the config.
type envRepairWiring struct {
	backupDir      string
	runtimeDir     string
	mihomoExternal bool
	systemProxy    *sysproxy.Service
	// verge names the ports Clash Verge's settings take; nil names none.
	verge *clientprofile.VergeDetector
}

func newEnvRepairWiring(cfg config.Config, proxy *sysproxy.Service, verge *clientprofile.VergeDetector) envRepairWiring {
	return envRepairWiring{
		backupDir: filepath.Join(cfg.DataDirectory, "envfix"), runtimeDir: filepath.Dir(cfg.RuntimeConfigPath),
		mihomoExternal: cfg.MihomoExternal, systemProxy: proxy, verge: verge,
	}
}

// envRepairOption serves /client/envfix; nil off Linux.
/*
一键修复环境: 预览后带备份清理代理残留, 可撤销
.agents/notes/implemented/feature/2026-12-29-env-repair.md
*/
func (c *clientProfile) envRepairOption(manager *mihomo.Manager, logger *slog.Logger) api.Option {
	wiring := c.envRepair
	daemon := func(ctx context.Context) envrepair.Daemon {
		facts := envrepair.Daemon{RuntimeDir: wiring.runtimeDir, SelfUID: os.Getuid(), PastPorts: envrepair.HistoricalPorts()}
		if wiring.verge != nil {
			facts.ForeignPorts = wiring.verge.ConfiguredPorts()
		}
		if status, err := c.service.Status(ctx); err == nil {
			facts.TUNActive = status.TUN.Active
			facts.SystemProxyOn, facts.MixedPort = status.SystemProxy.Enabled, status.Ports.Mixed
			configured := status.Ports.Configured
			for _, port := range []int{configured.Mixed, configured.Socks, configured.HTTP, status.Ports.Mixed, status.Ports.Socks, status.Ports.HTTP} {
				if port > 0 && !slices.Contains(facts.Ports, port) {
					facts.Ports = append(facts.Ports, port)
				}
			}
		}
		// An external (systemd) Mihomo has no pid of ours: no Mihomo is
		// ever ended then.
		status := manager.Status()
		if !wiring.mihomoExternal && (!status.Running || status.PID > 0) {
			facts.MihomoKnown = true
			if status.PID > 0 {
				facts.Mihomo = append(facts.Mihomo, status.PID)
			}
			facts.Mihomo = append(facts.Mihomo, status.DrainingPIDs...)
		}
		return facts
	}
	var proxies envrepair.ProxyStores
	if wiring.systemProxy != nil {
		proxies = wiring.systemProxy
	}
	system := envrepair.NewSystem(proxies, daemon)
	if system == nil {
		return nil
	}
	c.envProxies, _ = system.(envrepair.ProxyReader)
	repairer, err := envrepair.NewRepairer(system, wiring.backupDir)
	if err != nil {
		logger.Warn("environment repair unavailable", "component", "envrepair", "error", err)
		return nil
	}
	return api.WithEnvRepair(repairer)
}

// runEnvFix is `hx-pxyd envfix [--api URL] [--token-file PATH] [--json]
// [--apply ID ... | --apply-all] [--backups] [--undo BACKUP]`. Without a
// flag it only prints the preview (docs/CLIENT.md 修复环境).
func runEnvFix(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("hx-pxyd envfix", flag.ContinueOnError)
	flags.SetOutput(stderr)
	base := flags.String("api", os.Getenv("HX_PXY_URL"), "hx-pxyd address (default: 127.0.0.1:19390, then 127.0.0.1:19090)")
	tokenFile := flags.String("token-file", os.Getenv("HX_PXY_CLIENT_TOKEN_FILE"), "local client token file")
	asJSON := flags.Bool("json", false, "print the raw JSON answer")
	applyAll := flags.Bool("apply-all", false, "run every action of the preview hx-pxyd may run itself")
	backups := flags.Bool("backups", false, "list the backups")
	undo := flags.String("undo", "", "undo the backup with this id")
	var apply stringList
	flags.Var(&apply, "apply", "run the action with this id (repeatable)")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	client := &http.Client{Transport: &http.Transport{Proxy: nil}}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	daemon, token, err := findClientDaemon(ctx, client, *base, *tokenFile)
	if err != nil {
		return err
	}
	call := func(method, path string, body, out any) ([]byte, error) {
		return envFixCall(ctx, client, daemon, token, method, path, body, out)
	}
	var raw []byte
	switch {
	case *undo != "":
		var backup envrepair.Backup
		if raw, err = call(http.MethodPost, "/backups/"+*undo+"/undo", nil, &backup); err == nil && !*asJSON {
			fmt.Fprintf(stdout, "已撤销备份 %s (%d 项)\n", backup.ID, len(backup.Entries))
		}
	case *backups:
		var list struct {
			Backups []envrepair.Backup `json:"backups"`
		}
		if raw, err = call(http.MethodGet, "/backups", nil, &list); err == nil && !*asJSON {
			for _, backup := range list.Backups {
				state := ""
				if backup.UndoneAt != nil {
					state = " (已撤销)"
				}
				fmt.Fprintf(stdout, "%s  %d 项%s\n", backup.ID, len(backup.Entries), state)
			}
		}
	case *applyAll || len(apply) > 0:
		ids := []string(apply)
		if *applyAll {
			var plan envrepair.Plan
			if _, err = call(http.MethodGet, "", nil, &plan); err != nil {
				return err
			}
			for _, action := range plan.Actions {
				if action.Executable() {
					ids = append(ids, action.ID)
				}
			}
			if len(ids) == 0 {
				fmt.Fprintln(stdout, "没有需要修复的残留")
				return nil
			}
		}
		var result envrepair.ApplyResult
		if raw, err = call(http.MethodPost, "/apply", map[string]any{"ids": ids}, &result); err == nil && !*asJSON {
			printEnvFixResult(stdout, result)
		}
	default:
		var plan envrepair.Plan
		if raw, err = call(http.MethodGet, "", nil, &plan); err == nil && !*asJSON {
			printEnvFixPlan(stdout, plan)
		}
	}
	if err == nil && *asJSON {
		_, err = stdout.Write(append(raw, '\n'))
	}
	return err
}

type stringList []string

func (l *stringList) String() string         { return fmt.Sprint([]string(*l)) }
func (l *stringList) Set(value string) error { *l = append(*l, value); return nil }

func envFixCall(ctx context.Context, client *http.Client, base, token, method, path string, body, out any) ([]byte, error) {
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(encoded)
	}
	request, err := http.NewRequestWithContext(ctx, method, base+api.ClientPrefix+"envfix"+path, reader)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Content-Type", "application/json")
	response, err := client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("envfix request: %w", err)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusOK {
		var failure struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.Unmarshal(raw, &failure)
		return nil, fmt.Errorf("envfix answered %d %s: %s", response.StatusCode, failure.Error.Code, failure.Error.Message)
	}
	return raw, json.Unmarshal(raw, out)
}

var envFixPrivilegeLabels = map[envrepair.Privilege]string{
	envrepair.PrivilegeUser: "可修复", envrepair.PrivilegeNetAdmin: "可修复 (路由)",
	envrepair.PrivilegeRoot: "需 root, 手动", envrepair.PrivilegeReport: "只报告",
}

func printEnvFixPlan(out io.Writer, plan envrepair.Plan) {
	if len(plan.Actions) == 0 {
		fmt.Fprintln(out, "没有发现残留")
		return
	}
	table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(table, "ID\t处理\t说明")
	for _, action := range plan.Actions {
		fmt.Fprintf(table, "%s\t%s\t%s\n", action.ID, envFixPrivilegeLabels[action.Privilege], action.Summary)
		if action.Privilege == envrepair.PrivilegeRoot && action.Manual != "" {
			fmt.Fprintf(table, "\t\t手动: %s\n", action.Manual)
		}
	}
	_ = table.Flush()
	fmt.Fprintln(out, "预览而已, 什么都没改; 执行: hx-pxyd envfix --apply <ID> 或 --apply-all")
}

func printEnvFixResult(out io.Writer, result envrepair.ApplyResult) {
	table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	for _, item := range result.Results {
		line := fmt.Sprintf("%s\t%s", item.ID, item.Status)
		if item.Manual != "" {
			line += "\t手动: " + item.Manual
		} else if item.Error != "" {
			line += "\t" + item.Error
		}
		fmt.Fprintln(table, line)
	}
	_ = table.Flush()
	if result.BackupID != "" {
		fmt.Fprintf(out, "备份 %s; 撤销: hx-pxyd envfix --undo %s\n", result.BackupID, result.BackupID)
	}
}

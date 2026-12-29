package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

// diagnoseDaemons are where a desktop hx-pxyd with the client layer answers:
// the client's bundled daemon, then the desktop daemon (CLIENT_API §1).
var diagnoseDaemons = []string{"http://127.0.0.1:19390", "http://127.0.0.1:19090"}

// diagnoseStageLabels name the stages of clientprofile.DiagnoseResult.
var diagnoseStageLabels = map[string]string{
	clientprofile.StageController: "控制器", clientprofile.StageDNS: "DNS", clientprofile.StageLocal: "本机端口",
	clientprofile.StageConnect: "CONNECT", clientprofile.StageTLS: "TLS 握手", clientprofile.StageFirstByte: "首字节",
	clientprofile.StageRequest: "整个请求", clientprofile.StageNode204: "节点→204", clientprofile.StageNodeTarget: "节点→目标",
	clientprofile.StageDirect: "直连→目标",
}

// runDiagnose is `hx-pxyd diagnose [--api URL] [--token-file PATH] [--json]
// [url]`: with a URL it asks the running desktop daemon's client API for a
// staged diagnosis of that URL; without one it runs the whole-chain checkup
// (CLIENT_API §3.10). Either is printed (docs/CLIENT.md 排查).
/*
切换节点后断开旧连接; 分阶段诊断慢在哪一段
.agents/notes/implemented/feature/2026-12-20-client-diagnose.md
*/
func runDiagnose(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("hx-pxyd diagnose", flag.ContinueOnError)
	flags.SetOutput(stderr)
	base := flags.String("api", os.Getenv("HX_PXY_URL"), "hx-pxyd address (default: 127.0.0.1:19390, then 127.0.0.1:19090)")
	tokenFile := flags.String("token-file", os.Getenv("HX_PXY_CLIENT_TOKEN_FILE"), "local client token file (default: what the daemon advertises)")
	asJSON := flags.Bool("json", false, "print the raw JSON answer")
	flags.Usage = func() {
		fmt.Fprintln(stderr, "usage: hx-pxyd diagnose [--api URL] [--token-file PATH] [--json] [url]\n  without a url: check the whole chain (daemon, Mihomo, config, subscriptions, conflicts, system proxy, TUN, DNS, direct, proxy, remote)")
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	target := strings.TrimSpace(flags.Arg(0))
	if flags.NArg() > 1 {
		return errors.New("diagnose takes one URL")
	}
	client := &http.Client{Transport: &http.Transport{Proxy: nil}} // the daemon only trusts direct loopback callers
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	daemon, token, err := findClientDaemon(ctx, client, *base, *tokenFile)
	if err != nil {
		return err
	}
	if target == "" {
		return runCheckup(ctx, client, daemon, token, *asJSON, stdout)
	}
	raw, result, err := requestDiagnose(ctx, client, daemon, token, target)
	if err != nil {
		return err
	}
	if *asJSON {
		return printIndented(stdout, raw)
	}
	printDiagnose(stdout, daemon, result)
	return nil
}

// printIndented prints a JSON answer indented, or as it came when it is not
// JSON.
func printIndented(stdout io.Writer, raw []byte) error {
	var indented bytes.Buffer
	if json.Indent(&indented, raw, "", "  ") != nil {
		indented.Reset()
		indented.Write(raw)
	}
	_, err := fmt.Fprintln(stdout, indented.String())
	return err
}

type daemonInfo struct {
	Features        []string `json:"features"`
	ClientTokenFile string   `json:"client_token_file"`
}

// findClientDaemon picks the first daemon whose system/info lists the client
// layer and reads its local token.
func findClientDaemon(ctx context.Context, client *http.Client, base, tokenFile string) (string, string, error) {
	candidates := diagnoseDaemons
	if base = strings.TrimRight(strings.TrimSpace(base), "/"); base != "" {
		candidates = []string{base}
	}
	var reasons []string
	for _, candidate := range candidates {
		info, err := systemInfo(ctx, client, candidate)
		if err != nil {
			reasons = append(reasons, candidate+": "+err.Error())
			continue
		}
		if info.Features != nil && !slices.Contains(info.Features, "client") {
			reasons = append(reasons, candidate+": no client layer")
			continue
		}
		token, err := readClientToken(tokenFile, info.ClientTokenFile)
		if err != nil {
			return "", "", fmt.Errorf("%s: %w", candidate, err)
		}
		return candidate, token, nil
	}
	return "", "", fmt.Errorf("no hx-pxyd with the client layer answers (%s)", strings.Join(reasons, "; "))
}

func systemInfo(ctx context.Context, client *http.Client, base string) (daemonInfo, error) {
	callContext, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(callContext, http.MethodGet, base+"/api/v1/system/info", nil)
	if err != nil {
		return daemonInfo{}, err
	}
	response, err := client.Do(request)
	if err != nil {
		return daemonInfo{}, errors.New("not answering")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return daemonInfo{}, fmt.Errorf("system/info answered %d", response.StatusCode)
	}
	var info daemonInfo
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&info); err != nil {
		return daemonInfo{}, fmt.Errorf("system/info: %w", err)
	}
	return info, nil
}

// readClientToken reads the first token file that exists: the flag or
// HX_PXY_CLIENT_TOKEN_FILE, the one the daemon advertises, then the usual
// data directories (the Qt client's lookup order).
func readClientToken(explicit, advertised string) (string, error) {
	candidates := []string{explicit, advertised}
	if explicit != "" {
		candidates = []string{explicit}
	} else {
		home, _ := os.UserHomeDir()
		dataHome := os.Getenv("XDG_DATA_HOME")
		if dataHome == "" && home != "" {
			dataHome = filepath.Join(home, ".local", "share")
		}
		if dataHome != "" {
			candidates = append(candidates, filepath.Join(dataHome, "hx-pxy-client", clientprofile.TokenFileName),
				filepath.Join(dataHome, "hx-pxy", clientprofile.TokenFileName))
		}
		if directory := os.Getenv("HX_PXY_DATA_DIR"); directory != "" {
			candidates = append(candidates, filepath.Join(directory, clientprofile.TokenFileName))
		}
	}
	for _, path := range candidates {
		if path == "" {
			continue
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		if token := strings.TrimSpace(string(raw)); len(token) == 64 {
			return token, nil
		}
	}
	return "", errors.New("no readable client token file; pass --token-file")
}

func requestDiagnose(ctx context.Context, client *http.Client, base, token, target string) ([]byte, clientprofile.DiagnoseResult, error) {
	body, _ := json.Marshal(clientprofile.DiagnoseRequest{URL: target})
	raw, err := postClientAPI(ctx, client, base, token, "/api/v1/client/diagnose", body)
	if err != nil {
		return nil, clientprofile.DiagnoseResult{}, err
	}
	var result clientprofile.DiagnoseResult
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, clientprofile.DiagnoseResult{}, fmt.Errorf("decode diagnosis: %w", err)
	}
	return raw, result, nil
}

// postClientAPI posts body to one client API path and answers the raw 200
// body, or the error code and message the daemon gave.
func postClientAPI(ctx context.Context, client *http.Client, base, token, path string, body []byte) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, base+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Content-Type", "application/json")
	response, err := client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("%s request: %w", path, err)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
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
		return nil, fmt.Errorf("%s answered %d %s: %s", path, response.StatusCode, failure.Error.Code, failure.Error.Message)
	}
	return raw, nil
}

// printDiagnose writes the stage table and the verdict.
func printDiagnose(out io.Writer, daemon string, result clientprofile.DiagnoseResult) {
	fmt.Fprintf(out, "诊断 %s (经 %s)\n", result.URL, daemon)
	if len(result.Chains) > 0 {
		route := slices.Clone(result.Chains)
		slices.Reverse(route) // Mihomo lists the exit first; read it from the rule outwards
		rule := result.Rule
		if result.RulePayload != "" {
			rule += "," + result.RulePayload
		}
		fmt.Fprintf(out, "规则 %s → %s\n", rule, strings.Join(route, " → "))
	}
	table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(table, "阶段\t耗时\t状态\t说明")
	for _, stage := range result.Stages {
		label := diagnoseStageLabels[stage.Name]
		if label == "" {
			label = stage.Name
		}
		elapsed, state := "-", "失败"
		if stage.Ms > 0 {
			elapsed = fmt.Sprintf("%d ms", stage.Ms)
		}
		switch {
		case stage.Skipped:
			state = "跳过"
		case stage.OK:
			state = "正常"
		}
		fmt.Fprintf(table, "%s\t%s\t%s\t%s\n", label, elapsed, state, stage.Detail)
	}
	_ = table.Flush()
	fmt.Fprintf(out, "结论 %s: %s\n", result.Verdict, result.Summary)
}

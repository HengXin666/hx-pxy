package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"text/tabwriter"

	"github.com/HengXin666/hx-pxy/internal/checkup"
)

// checkupMarks are the status column of `hx-pxyd diagnose` without a URL.
var checkupMarks = map[string]string{
	checkup.StatusPass: "正常", checkup.StatusWarn: "注意", checkup.StatusFail: "故障", checkup.StatusSkip: "跳过",
}

// runCheckup prints the checkup (cmd/hx-pxyd/checkup.go carries the decision note).
func runCheckup(ctx context.Context, client *http.Client, daemon, token string, asJSON bool, stdout io.Writer) error {
	raw, err := postClientAPI(ctx, client, daemon, token, "/api/v1/client/checkup", []byte("{}"))
	if err != nil {
		return err
	}
	if asJSON {
		return printIndented(stdout, raw)
	}
	var report checkup.Report
	if err := json.Unmarshal(raw, &report); err != nil {
		return fmt.Errorf("decode checkup: %w", err)
	}
	printCheckup(stdout, daemon, report)
	return nil
}

// printCheckup writes the chain, then the cause and fix of each link that
// is not fine.
func printCheckup(out io.Writer, daemon string, report checkup.Report) {
	fmt.Fprintf(out, "链路体检 (经 %s, %d ms)\n", daemon, report.DurationMs)
	table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(table, "检查\t状态\t说明")
	for _, check := range report.Checks {
		fmt.Fprintf(table, "%s\t%s\t%s\n", check.Title, checkupMarks[check.Status], check.Detail)
	}
	_ = table.Flush()
	for _, check := range report.Checks {
		if check.Status != checkup.StatusFail && check.Status != checkup.StatusWarn {
			continue
		}
		fmt.Fprintf(out, "\n%s: %s\n  建议: %s\n", check.Title, check.Cause, check.Fix)
		if check.Repairable {
			fmt.Fprintf(out, "  可一键修复: %s\n", check.Action)
		}
		if check.Manual != "" {
			fmt.Fprintf(out, "  命令: %s\n", check.Manual)
		}
	}
	fmt.Fprintf(out, "\n结论 %s: %s\n", report.Verdict, report.Summary)
}

package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/HengXin666/hx-pxy/internal/adopt"
	"github.com/HengXin666/hx-pxy/internal/config"
)

// runAdopt is `hx-pxyd adopt --from <client data dir> [--data-dir <target>]
// [--dry-run] [--json]`: the offline import of internal/adopt. The target
// defaults to HX_PXY_DATA_DIR / HX_PXY_DATABASE / HX_PXY_MASTER_KEY like the
// daemon itself. See docs/CLIENT_UNIFY.md §5.
func runAdopt(args []string, stdout, stderr io.Writer) error {
	cfg := config.Default()
	home, _ := os.UserHomeDir()
	flags := flag.NewFlagSet("hx-pxyd adopt", flag.ContinueOnError)
	flags.SetOutput(stderr)
	from := flags.String("from", filepath.Join(home, ".local/share/hx-pxy-client"), "data directory of the bundled client daemon (read only)")
	dataDirectory := flags.String("data-dir", cfg.DataDirectory, "target data directory (the daemon must be stopped)")
	database := flags.String("database", "", "target SQLite path (default <data-dir>/hx-pxy.db, or HX_PXY_DATABASE)")
	masterKey := flags.String("master-key", "", "target master key (default <data-dir>/master.key, or HX_PXY_MASTER_KEY)")
	runtimeConfig := flags.String("runtime-config", "", "target active Mihomo config path; geo databases go next to it")
	dryRun := flags.Bool("dry-run", false, "import into a scratch copy of the target and report; write nothing")
	asJSON := flags.Bool("json", false, "print the report as JSON")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	target := adopt.Target{DataDirectory: *dataDirectory, DatabasePath: *database, MasterKeyPath: *masterKey}
	// The daemon's own environment overrides apply when the flags are unset.
	if target.DatabasePath == "" && os.Getenv("HX_PXY_DATABASE") != "" {
		target.DatabasePath = cfg.DatabasePath
	}
	if target.MasterKeyPath == "" && os.Getenv("HX_PXY_MASTER_KEY") != "" {
		target.MasterKeyPath = cfg.MasterKeyPath
	}
	if *runtimeConfig != "" {
		target.RuntimeDirectory = filepath.Dir(*runtimeConfig)
	} else if os.Getenv("HX_PXY_RUNTIME_CONFIG") != "" {
		target.RuntimeDirectory = filepath.Dir(cfg.RuntimeConfigPath)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	report, err := adopt.Run(ctx, adopt.Options{From: *from, Into: target, DryRun: *dryRun})
	if err != nil {
		return err
	}
	if *asJSON {
		encoder := json.NewEncoder(stdout)
		encoder.SetIndent("", "  ")
		return encoder.Encode(report)
	}
	printAdoptReport(stdout, report, *from, *dataDirectory)
	return nil
}

func printAdoptReport(out io.Writer, report adopt.Report, from, into string) {
	mode := "imported"
	if report.DryRun {
		mode = "would import (dry run, nothing written)"
	}
	fmt.Fprintf(out, "adopt %s -> %s: %s\n", from, into, mode)
	for _, profile := range report.Profiles {
		line := fmt.Sprintf("  profile %-12s %-9s %s", profile.ID, profile.Action, profile.Name)
		if profile.Reason != "" {
			line += " (" + profile.Reason + ")"
		}
		fmt.Fprintln(out, line)
	}
	fmt.Fprintf(out, "  enhancements create=%d update=%d unchanged=%d\n", report.Enhancements.Create, report.Enhancements.Update, report.Enhancements.Unchanged)
	fmt.Fprintf(out, "  selections   create=%d update=%d unchanged=%d\n", report.Selections.Create, report.Selections.Update, report.Selections.Unchanged)
	fmt.Fprintf(out, "  settings     %s (active profile %q)\n", report.Settings, report.ActiveProfile)
	if len(report.GeoData) > 0 {
		fmt.Fprintf(out, "  geo data     %v\n", report.GeoData)
	}
	if !report.DryRun {
		fmt.Fprintln(out, "start the daemon with HX_PXY_CLIENT_LAYER=1 to serve the imported client layer")
	}
}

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
	"syscall"
	"time"

	"github.com/HengXin666/hx-pxy/internal/config"
	"github.com/HengXin666/hx-pxy/internal/instance"
	"github.com/HengXin666/hx-pxy/internal/store"
)

// migrateCapability is in the usage text and so in the binary: install.sh
// greps for it before running `migrate`, because an hx-pxyd without the
// subcommand would ignore the argument and start a control plane instead.
const migrateCapability = "hx-pxyd-migrate-v1"

// migrateStatus is what `migrate --status` prints: the database's schema as
// this program sees it, without migrating.
type migrateStatus struct {
	Exists bool `json:"exists"`
	store.SchemaState
	ProgramVersion string `json:"program_version"`
}

// runMigrate is `hx-pxyd migrate --check|--status|--restore-snapshot
// --database <db>`, the offline schema tools the installer (install.sh)
// runs around an upgrade. Each prints one JSON line on stdout and exits
// non-zero on failure. None of them migrates the live database:
//
//   - --check migrates a scratch copy and quick_checks it (store.CheckMigration).
//   - --status reports version, supported and compat_from read-only.
//   - --restore-snapshot puts <db>.pre-v<N> back (N defaults to the newest
//     schema this program knows, the target it migrated to) and keeps the
//     replaced database as <db>.failed-<ts>; the control plane must be stopped.
/*
服务端升级预检, 失败回滚连库一起恢复 (#110)
.agents/notes/implemented/feature/2026-12-23-server-upgrade-rollback.md
*/
func runMigrate(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("hx-pxyd migrate", flag.ContinueOnError)
	flags.SetOutput(stderr)
	database := flags.String("database", config.Default().DatabasePath, "SQLite database path")
	check := flags.Bool("check", false, "migrate a scratch copy and quick_check it; the database is only read")
	status := flags.Bool("status", false, "print the schema version, supported version and compat_from")
	restore := flags.Bool("restore-snapshot", false, "put the pre-migration snapshot back (control plane stopped)")
	target := flags.Int("version", 0, "with --restore-snapshot: restore <db>.pre-v<version> (default: this program's newest schema)")
	dataDirectory := flags.String("data-dir", "", "with --restore-snapshot: the daemon's data directory (default: the database's)")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	modes := 0
	for _, set := range []bool{*check, *status, *restore} {
		if set {
			modes++
		}
	}
	if modes != 1 || flags.NArg() != 0 {
		return errors.New("usage: hx-pxyd migrate --check|--status|--restore-snapshot [--database PATH] (" + migrateCapability + ")")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	// Run as root by the installer: SQLite may leave a WAL/SHM behind that the
	// unprivileged daemon could then not open.
	defer keepSidecarOwner(*database)
	encoder := json.NewEncoder(stdout)
	switch {
	case *check:
		result, err := store.CheckMigration(ctx, *database)
		_ = encoder.Encode(result)
		return err
	case *status:
		state, err := store.InspectSchema(ctx, *database)
		if errors.Is(err, os.ErrNotExist) {
			missing := store.SchemaState{Supported: store.LatestSchemaVersion()}
			return encoder.Encode(migrateStatus{SchemaState: missing, ProgramVersion: version})
		}
		if err != nil {
			return err
		}
		return encoder.Encode(migrateStatus{Exists: true, SchemaState: state, ProgramVersion: version})
	default:
		directory := *dataDirectory
		if directory == "" {
			directory = filepath.Dir(*database)
		}
		if err := instance.CheckStopped(directory); err != nil {
			return fmt.Errorf("refusing to replace the database: %w", err)
		}
		snapshot := *target
		if snapshot == 0 {
			snapshot = store.LatestSchemaVersion()
		}
		restored, failed, err := store.RestoreMigrationBackup(ctx, *database, snapshot, time.Now())
		if err != nil {
			return err
		}
		fmt.Fprintf(stderr, "restored %s from schema %d; the replaced database is kept as %s\n", *database, restored.Version, failed)
		return encoder.Encode(map[string]any{"restored": restored, "failed_database": failed})
	}
}

// keepSidecarOwner gives a WAL or SHM file of the database the owner of the
// database itself when this process (root) created it.
func keepSidecarOwner(database string) {
	if os.Geteuid() != 0 {
		return
	}
	info, err := os.Stat(database)
	if err != nil {
		return
	}
	owner, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		if sidecar, err := os.Stat(database + suffix); err == nil {
			if stat, ok := sidecar.Sys().(*syscall.Stat_t); ok && (stat.Uid != owner.Uid || stat.Gid != owner.Gid) {
				_ = os.Lchown(database+suffix, int(owner.Uid), int(owner.Gid))
			}
		}
	}
}

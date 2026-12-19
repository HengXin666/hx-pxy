// Package adopt imports the client layer state of a bundled desktop client
// daemon (the HX-Pxy AppImage's data directory, ~/.local/share/hx-pxy-client)
// into another hx-pxyd data directory, normally the server-profile daemon
// that runs with HX_PXY_CLIENT_LAYER=1 on 127.0.0.1:19090.
//
// It is offline and conservative: the source directory is only read (its
// database is copied to a scratch directory first, its lock is probed
// read-only), the target daemon must be stopped (its lock is held for the
// whole run), every subscription URL is opened with the source master key and
// sealed again with the target's, and the import lands in one transaction.
// Running it twice imports nothing the second time. --dry-run performs the
// same import against a scratch copy of the target and reports it.
// See docs/CLIENT_UNIFY.md §5
package adopt

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
	"github.com/HengXin666/hx-pxy/internal/instance"
	"github.com/HengXin666/hx-pxy/internal/secret"
	"github.com/HengXin666/hx-pxy/internal/store"
)

// File names inside a data directory (internal/config defaults).
const (
	DatabaseFile  = "hx-pxy.db"
	MasterKeyFile = "master.key"
	RuntimeDir    = "runtime"
)

// Target is the data directory adopt writes into.
type Target struct {
	DataDirectory    string
	DatabasePath     string
	MasterKeyPath    string
	RuntimeDirectory string
}

// TargetIn is the default layout of a data directory.
/*
桌面守护进程 = 19090 上的 server 形态 hx-pxyd 加客户端层
.agents/notes/implemented/architecture/2026-12-19-client-layer-on-server.md
*/
func TargetIn(dataDirectory string) Target {
	return Target{
		DataDirectory:    dataDirectory,
		DatabasePath:     filepath.Join(dataDirectory, DatabaseFile),
		MasterKeyPath:    filepath.Join(dataDirectory, MasterKeyFile),
		RuntimeDirectory: filepath.Join(dataDirectory, RuntimeDir),
	}
}

// Options select the source, the target and whether to write.
type Options struct {
	From   string
	Into   Target
	DryRun bool
}

// Run imports and reports what it imported (or, with DryRun, would import).
func Run(ctx context.Context, options Options) (Report, error) {
	report := Report{DryRun: options.DryRun}
	from, into, err := resolvePaths(options)
	if err != nil {
		return report, err
	}
	if err := instance.CheckStopped(from); err != nil {
		return report, fmt.Errorf("source daemon is running; stop it first (systemctl --user stop hx-pxy-client-daemon.service): %w", err)
	}
	if !options.DryRun {
		if err := os.MkdirAll(into.DataDirectory, 0o700); err != nil {
			return report, fmt.Errorf("create target data directory: %w", err)
		}
		lock, err := instance.Acquire(into.DataDirectory)
		if err != nil {
			return report, fmt.Errorf("target daemon is running; stop it first: %w", err)
		}
		defer lock.Close()
	}
	scratch, err := os.MkdirTemp("", "hx-pxyd-adopt-")
	if err != nil {
		return report, err
	}
	defer os.RemoveAll(scratch)

	source, err := openCopy(ctx, filepath.Join(from, DatabaseFile), filepath.Join(scratch, "source.db"), true)
	if err != nil {
		return report, fmt.Errorf("read source database: %w", err)
	}
	defer source.Close()
	state, err := readState(ctx, source)
	if err != nil {
		return report, err
	}
	sourceKey, err := loadExistingKey(filepath.Join(from, MasterKeyFile))
	if err != nil && state.hasSealedURLs() {
		return report, fmt.Errorf("source master key: %w", err)
	}

	target, err := openTarget(ctx, into, scratch, options.DryRun)
	if err != nil {
		return report, fmt.Errorf("open target database: %w", err)
	}
	defer target.Close()
	targetKey, err := targetBox(into.MasterKeyPath, options.DryRun)
	if err != nil {
		return report, fmt.Errorf("target master key: %w", err)
	}

	planned, err := plan(ctx, state, target, sourceKey, targetKey, &report)
	if err != nil {
		return report, err
	}
	if planned.changes() {
		// A dry run applies to the scratch copy, so a constraint the real
		// run would hit shows up here too.
		if err := target.ImportClientState(ctx, planned.ClientImport); err != nil {
			return report, err
		}
	}
	report.GeoData, err = geoData(filepath.Join(from, RuntimeDir), into.RuntimeDirectory, options.DryRun)
	if err != nil {
		return report, fmt.Errorf("copy geo databases: %w", err)
	}
	return report, nil
}

func resolvePaths(options Options) (string, Target, error) {
	if options.From == "" || options.Into.DataDirectory == "" {
		return "", Target{}, errors.New("both --from and the target data directory are required")
	}
	from, err := filepath.Abs(options.From)
	if err != nil {
		return "", Target{}, err
	}
	into := options.Into
	defaults := TargetIn(into.DataDirectory)
	for _, field := range []*string{&into.DataDirectory, &into.DatabasePath, &into.MasterKeyPath, &into.RuntimeDirectory} {
		if *field == "" {
			continue
		}
		if *field, err = filepath.Abs(*field); err != nil {
			return "", Target{}, err
		}
	}
	if into.DatabasePath == "" {
		into.DatabasePath = defaults.DatabasePath
	}
	if into.MasterKeyPath == "" {
		into.MasterKeyPath = defaults.MasterKeyPath
	}
	if into.RuntimeDirectory == "" {
		into.RuntimeDirectory = defaults.RuntimeDirectory
	}
	if from == into.DataDirectory {
		return "", Target{}, errors.New("source and target are the same data directory")
	}
	if info, err := os.Stat(filepath.Join(from, DatabaseFile)); err != nil || !info.Mode().IsRegular() {
		return "", Target{}, fmt.Errorf("%s has no %s; is it an hx-pxy data directory?", from, DatabaseFile)
	}
	return from, into, nil
}

// openCopy copies a database and its WAL into the scratch directory and
// opens the copy (running migrations on the copy, never on the original).
func openCopy(ctx context.Context, original, copyPath string, required bool) (*store.Store, error) {
	copied, err := copyFile(original, copyPath)
	if err != nil {
		return nil, err
	}
	if !copied && required {
		return nil, fmt.Errorf("%s does not exist", original)
	}
	if copied {
		if _, err := copyFile(original+"-wal", copyPath+"-wal"); err != nil {
			return nil, err
		}
	}
	return store.Open(ctx, copyPath)
}

func openTarget(ctx context.Context, into Target, scratch string, dryRun bool) (*store.Store, error) {
	if dryRun {
		return openCopy(ctx, into.DatabasePath, filepath.Join(scratch, "target.db"), false)
	}
	return store.Open(ctx, into.DatabasePath)
}

// copyFile copies a regular file; false when the source does not exist.
func copyFile(source, destination string) (bool, error) {
	input, err := os.Open(source)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer input.Close()
	output, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return false, err
	}
	if _, err := io.Copy(output, input); err != nil {
		_ = output.Close()
		return false, err
	}
	return true, output.Close()
}

// loadExistingKey opens a master key without ever creating one.
func loadExistingKey(path string) (*secret.Box, error) {
	if _, err := os.Stat(path); err != nil {
		return nil, err
	}
	return secret.LoadOrCreate(path)
}

// targetBox is the target master key; a dry run against a directory without
// one uses a throwaway key instead of creating the file.
func targetBox(path string, dryRun bool) (*secret.Box, error) {
	if !dryRun {
		return secret.LoadOrCreate(path)
	}
	if box, err := loadExistingKey(path); !errors.Is(err, os.ErrNotExist) {
		return box, err
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	return secret.New(key)
}

// geoData copies the geo databases the target runtime lacks (never
// overwriting); a dry run only lists them.
func geoData(source, target string, dryRun bool) ([]string, error) {
	if !dryRun {
		return clientprofile.SeedGeoData(source, target)
	}
	var missing []string
	for _, name := range clientprofile.GeoDataFiles {
		if _, err := os.Stat(filepath.Join(source, name)); err != nil {
			continue
		}
		if _, err := os.Stat(filepath.Join(target, name)); errors.Is(err, os.ErrNotExist) {
			missing = append(missing, name)
		}
	}
	return missing, nil
}

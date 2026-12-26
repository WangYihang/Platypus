package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/WangYihang/Platypus/internal/backup"
	"github.com/WangYihang/Platypus/internal/core/artifact"
	"github.com/WangYihang/Platypus/internal/linkkey"
	"github.com/WangYihang/Platypus/internal/releases"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/utils/config"
	"github.com/WangYihang/Platypus/pkg/version"
)

type upgradeCheckCmd struct {
	To       string `arg:"" optional:"" placeholder:"VERSION" help:"The new version, as v2.1.0; the newest one without it."`
	Save     string `name:"save" placeholder:"PATH" help:"Also download the program of that version, checked, to this file."`
	Identity bool   `name:"identity" help:"Only print the key that agents know this server by, and its number of hosts."`
}

func runUpgradeCheck(cfg *config.Options, cmd upgradeCheckCmd) int {
	ctx, stop := interruptible()
	defer stop()
	if err := upgradeCheck(ctx, cfg, cmd, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "platypus-server upgrade-check:", err)
		return 1
	}
	return 0
}

// upgradeCheck writes key=value lines for scripts/upgrade.sh to out, and says
// the same to people.
func upgradeCheck(ctx context.Context, cfg *config.Options, cmd upgradeCheckCmd, out, say io.Writer) error {
	if cmd.Identity {
		return printIdentity(ctx, cfg, out)
	}
	if version.Edition != "" {
		return fmt.Errorf("this server is %s, and the releases that this command knows are of the open edition: get the new version where you got this one", version.Full())
	}
	to, err := upgradeTarget(ctx, cmd.To)
	if err != nil {
		return err
	}
	client, err := releases.ClientFor(cfg.ReleaseURL, version.Repo, to)
	if err != nil {
		return err
	}
	next, err := client.Release(ctx, to)
	if err != nil {
		return err
	}
	s, err := schemaOf(ctx, cfg)
	if err != nil {
		return err
	}
	back, err := wayBack(s, next, storage.IsSQLite(cfg.DatabaseDSN()))
	if err != nil {
		return err
	}
	need, err := roomForUpgrade(cfg)
	if err != nil {
		return err
	}
	fmt.Fprintf(say, "This server   %s, database schema %d\nNew version   %s, database schema %d\n", version.Version, s.database, to, next.Schema)
	fmt.Fprintf(say, "What is new   https://github.com/%s/releases/tag/%s\n", version.Repo, to)
	fmt.Fprintf(say, "Going back    %s\n", map[string]string{
		"plain":  "is possible without a loss",
		"backup": "needs the backup: what the server stores after it would be lost",
		"dump":   "can need a dump of PostgreSQL: make one now, this script does not",
	}[back])
	warnOwnAgents(ctx, cfg, to, say)
	if cmd.Save != "" {
		if err := saveServer(ctx, client, cmd.Save); err != nil {
			return err
		}
	}
	_, err = fmt.Fprintf(out, "from=%s\nto=%s\nimage=%s\nback=%s\nneed_mb=%d\n", version.Version, to, next.Images["server"], back, need>>20+1)
	return err
}

// printIdentity tells this server from another one, such as one that started
// with an empty database.
func printIdentity(ctx context.Context, cfg *config.Options, out io.Writer) error {
	db, err := storage.OpenExisting(cfg.DatabaseDSN())
	if err != nil {
		return err
	}
	key, errKey := linkkey.New(db).Primary(ctx)
	hosts, errHosts := db.CountHosts(ctx)
	if err := errors.Join(errKey, errHosts, db.Close()); err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, key.Encoded(), hosts)
	return err
}

// upgradeTarget is the version to upgrade to, which is newer than this one.
func upgradeTarget(ctx context.Context, to string) (string, error) {
	if to == "" {
		if !version.IsRelease(version.Version) {
			return "", fmt.Errorf("this server is the build %s and no release: name the version to upgrade to", version.Version)
		}
		newest, err := releases.Newest(ctx, &http.Client{Timeout: 30 * time.Second}, version.Repo, version.Version)
		if err != nil {
			return "", fmt.Errorf("find the newest version: %w; or name a version", err)
		}
		if newest == "" {
			return "", fmt.Errorf("%s is the newest version", version.Version)
		}
		return newest, nil
	}
	canonical := version.Canonical(to)
	switch {
	case canonical == "":
		return "", fmt.Errorf("%q is not a version such as v2.1.0", to)
	case version.Compare(canonical, version.Version) == 0:
		return "", fmt.Errorf("this server is %s already", canonical)
	case version.Compare(canonical, version.Version) < 0:
		return "", fmt.Errorf("%s is older than this server, %s: to go back, restore the backup from before the upgrade", canonical, version.Version)
	}
	return canonical, nil
}

// schemas are the schema of the database and the newest one this server knows.
type schemas struct{ database, server int64 }

func schemaOf(ctx context.Context, cfg *config.Options) (schemas, error) {
	db, err := storage.OpenExisting(cfg.DatabaseDSN())
	if err != nil {
		return schemas{}, err
	}
	var s schemas
	var errDB, errServer error
	s.database, errDB = db.SchemaVersion(ctx)
	s.server, errServer = storage.ExpectedSchemaVersion()
	return s, errors.Join(errDB, errServer, db.Close())
}

// wayBack is what going back from next to this server needs: "plain", "backup",
// or "dump" with PostgreSQL, which has its own tools.
func wayBack(s schemas, next *releases.Release, sqlite bool) (string, error) {
	switch {
	case next.Schema < s.database:
		return "", fmt.Errorf("%s knows the database up to schema %d, and this one has %d: this server is a newer build", next.Version, next.Schema, s.database)
	case !sqlite:
		return "dump", nil
	case next.SchemaRequires <= s.server:
		return "plain", nil
	}
	return "backup", nil
}

// roomForUpgrade is the size that the backup can have. In the data directory
// there must be room for a copy and for migrations that write tables again.
func roomForUpgrade(cfg *config.Options) (int64, error) {
	if !storage.IsSQLite(cfg.DatabaseDSN()) {
		return 0, nil
	}
	path := storage.SQLiteFile(cfg.DatabaseDSN())
	st, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	return st.Size(), backup.EnoughSpace(path, 2)
}

// warnOwnAgents names agents in the data directory that are no release: they
// win over those of the new version, for ever.
func warnOwnAgents(ctx context.Context, cfg *config.Options, to string, say io.Writer) {
	dir := cfg.ReleasesDir()
	store, err := artifact.NewLocalStore(dir)
	if err != nil {
		return
	}
	raw, err := store.GetObject(ctx, fmt.Sprintf(artifact.ManifestKeyFmt, settings.DefaultDistributorChannel))
	if err != nil {
		return
	}
	var m struct {
		Version string `json:"version"`
	}
	if json.Unmarshal(raw, &m) != nil || version.OlderRelease(m.Version, to) {
		return
	}
	fmt.Fprintf(say, "Agents        hosts go on getting %s from %s, and not the agents of %s; delete that folder if this is not what you want\n", m.Version, dir, to)
}

// saveServer downloads the program for this platform.
func saveServer(ctx context.Context, client *releases.Client, path string) error {
	sums, err := client.Checksums(ctx)
	if err != nil {
		return err
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return err
	}
	if err := client.DownloadListed(ctx, sums, "platypus-server_"+runtime.GOOS+"_"+runtime.GOARCH, path); err != nil {
		return err
	}
	return os.Chmod(path, 0o755) //nolint:gosec // G302: a program
}

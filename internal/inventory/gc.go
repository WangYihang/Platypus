package inventory

import (
	"context"
	"log/slog"
	"time"

	"github.com/WangYihang/Platypus/internal/metrics"
	"github.com/WangYihang/Platypus/internal/storage"
)

// GCSettings supplies the limits on history, login events, changes and network
// machines. The settings
// registry implements it; values are re-read on every sweep so admin
// edits apply without a restart. 0 disables a limit.
type GCSettings interface {
	InventoryHistoryRetentionDays() int
	InventoryHistoryMaxEntriesPerHost() int
	InventoryAuthEventsRetentionDays() int
	InventoryAuthEventsMaxPerHost() int
	InventoryChangesRetentionDays() int
	InventoryChangesMaxPerHost() int
	// InventoryFileVersionsRetentionDays is about watched files.
	InventoryFileVersionsRetentionDays() int
	InventoryNeighboursRetentionDays() int
	// InventoryBackupHistoryRetentionDays is about backups.
	InventoryBackupHistoryRetentionDays() int
}

// GC prunes command history, login events, changes, network machines and backups by age,
// the first three also by per-host count, sums old failed logins,
// and publishes inventory storage metrics. Environment snapshots need no
// pruning: there is one row per host, removed with the host.
type GC struct {
	db       *storage.DB
	settings GCSettings
	logger   *slog.Logger
	interval time.Duration
	batch    int
	now      func() time.Time
}

// NewGC builds a GC sweeping every hour.
func NewGC(db *storage.DB, settings GCSettings, logger *slog.Logger) *GC {
	if logger == nil {
		logger = slog.Default()
	}
	return &GC{
		db:       db,
		settings: settings,
		logger:   logger.With(slog.String("component", "inventory.gc")),
		interval: time.Hour,
		batch:    5000,
		now:      time.Now,
	}
}

// Run sweeps once shortly after start (so the metrics are populated)
// and then every interval, until ctx is cancelled.
func (g *GC) Run(ctx context.Context) {
	first := time.NewTimer(time.Minute)
	defer first.Stop()
	select {
	case <-ctx.Done():
		return
	case <-first.C:
		g.Sweep(ctx)
	}
	ticker := time.NewTicker(g.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			g.Sweep(ctx)
		}
	}
}

// GCResult is what one sweep deleted.
type GCResult struct {
	Expired int64
	Trimmed int64
}

// Sweep runs one GC pass. Errors are logged, never returned: the
// next sweep retries. Running it on several replicas at once is safe;
// the deletes are idempotent.
func (g *GC) Sweep(ctx context.Context) GCResult {
	start := time.Now()
	defer func() { metrics.InventoryGC(time.Since(start)) }()
	var res GCResult
	for _, k := range []struct {
		what      string
		days, max int
		expire    func(ctx context.Context, cutoffUnix int64, batch int) (int64, error)
		trim      func(ctx context.Context, maxPerHost int) (int64, error)
	}{
		{
			"command history", g.settings.InventoryHistoryRetentionDays(), g.settings.InventoryHistoryMaxEntriesPerHost(),
			g.db.CommandHistory().DeleteNotSeenSince, g.db.CommandHistory().TrimPerHost,
		},
		{
			"login events", g.settings.InventoryAuthEventsRetentionDays(), g.settings.InventoryAuthEventsMaxPerHost(),
			g.db.AuthEvents().DeleteBefore, g.db.AuthEvents().TrimPerHost,
		},
		{
			"changes", g.settings.InventoryChangesRetentionDays(), g.settings.InventoryChangesMaxPerHost(),
			g.db.InventoryChanges().DeleteBefore, g.db.InventoryChanges().TrimPerHost,
		},
		{"file versions", g.settings.InventoryFileVersionsRetentionDays(), 0, g.db.FileIntegrity().DeleteBefore, nil},
		{what: "network machines", days: g.settings.InventoryNeighboursRetentionDays(), expire: g.db.NetworkMachines().DeleteNotSeenSince},
		{what: "backup files", days: g.settings.InventoryBackupHistoryRetentionDays(), expire: g.db.Backups().DeleteBefore},
	} {
		if k.days > 0 {
			n, err := k.expire(ctx, g.now().Add(-time.Duration(k.days)*24*time.Hour).Unix(), g.batch)
			res.Expired += n
			g.report(k.what, "retention", n, err)
		}
		if k.max > 0 {
			n, err := k.trim(ctx, k.max)
			res.Trimmed += n
			g.report(k.what, "per_host_cap", n, err)
		}
	}
	n, err := g.db.FileIntegrity().DeleteUnusedContents(ctx)
	g.report("file contents", "unused", n, err)
	g.publishUsage(ctx)
	// Last, as it can take long after an upgrade.
	n, err = g.db.AuthEvents().SumFailed(ctx, g.now())
	g.report("failed logins", "summed", n, err)
	return res
}

func (g *GC) report(what, reason string, n int64, err error) {
	metrics.InventoryGCDeleted(reason, n)
	if err != nil {
		g.logger.Warn("inventory gc", slog.String("what", what), slog.String("reason", reason), slog.String("error", err.Error()))
		return
	}
	if n > 0 {
		g.logger.Info("inventory purged", slog.String("what", what), slog.String("reason", reason), slog.Int64("rows", n))
	}
}

func (g *GC) publishUsage(ctx context.Context) {
	u, err := g.db.InventoryUsage(ctx)
	if err != nil {
		g.logger.Warn("inventory usage", slog.String("error", err.Error()))
		return
	}
	metrics.InventoryStored("env_snapshot", u.EnvSnapshots, u.EnvStoredBytes)
	metrics.InventoryStored("env_snapshot_raw", -1, u.EnvRawBytes)
	metrics.InventoryStored("command_history", u.HistoryEntries, u.HistoryStoredBytes)
	metrics.InventoryStored("ssh_audit", u.SSHAudits, u.SSHAuditBytes)
	metrics.InventoryStored("ssh_key", u.SSHKeys, u.SSHKeyBytes)
	metrics.InventoryStored("auth_event", u.AuthEvents, u.AuthEventBytes)
	metrics.InventoryStored("autostart_entry", u.AutostartEntries, u.AutostartEntryBytes)
	metrics.InventoryStored("container", u.Containers, u.ContainerBytes)
	metrics.InventoryStored("container_image", u.ContainerImages, u.ContainerImageBytes)
	for kind, n := range u.AuditItems {
		metrics.InventoryStored(kind, n.Rows, n.Bytes)
	}
}

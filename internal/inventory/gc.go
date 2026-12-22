package inventory

import (
	"context"
	"log/slog"
	"time"

	"github.com/WangYihang/Platypus/internal/metrics"
	"github.com/WangYihang/Platypus/internal/storage"
)

// GCSettings supplies the command history limits. The settings
// registry implements it; values are re-read on every sweep so admin
// edits apply without a restart. 0 disables a limit.
type GCSettings interface {
	InventoryHistoryRetentionDays() int
	InventoryHistoryMaxEntriesPerHost() int
}

// GC prunes command history by age and per-host count and publishes
// inventory storage metrics (#465). Environment snapshots need no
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
	repo := g.db.CommandHistory()
	if days := g.settings.InventoryHistoryRetentionDays(); days > 0 {
		cutoff := g.now().Add(-time.Duration(days) * 24 * time.Hour).Unix()
		n, err := repo.DeleteNotSeenSince(ctx, cutoff, g.batch)
		res.Expired = n
		g.report("retention", n, err)
	}
	if limit := g.settings.InventoryHistoryMaxEntriesPerHost(); limit > 0 {
		n, err := repo.TrimPerHost(ctx, limit)
		res.Trimmed = n
		g.report("per_host_cap", n, err)
	}
	g.publishUsage(ctx)
	return res
}

func (g *GC) report(reason string, n int64, err error) {
	metrics.InventoryGCDeleted(reason, n)
	if err != nil {
		g.logger.Warn("command history gc", slog.String("reason", reason), slog.String("error", err.Error()))
		return
	}
	if n > 0 {
		g.logger.Info("command history purged", slog.String("reason", reason), slog.Int64("rows", n))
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
}

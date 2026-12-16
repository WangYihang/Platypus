package main

import (
	"context"
	"io/fs"
	"net"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/api"
	"github.com/WangYihang/Platypus/internal/core"
	corepluginpkg "github.com/WangYihang/Platypus/internal/core/plugin"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/metrics"
	"github.com/WangYihang/Platypus/internal/ops"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/utils/config"
	"github.com/WangYihang/Platypus/internal/utils/update"
)

// dataDirProbeTTL caches the data-dir writability probe so frequent
// readiness probes cannot hammer the disk.
const dataDirProbeTTL = 5 * time.Second

// readinessProbes are the /readyz checks: the database answers a
// ping, its schema is at the version this binary migrates to, and the
// data dir accepts new files.
func readinessProbes(cfg *config.Options, db *storage.DB) (*ops.Probes, error) {
	want, err := storage.ExpectedSchemaVersion()
	if err != nil {
		return nil, err
	}
	return ops.NewProbes(
		ops.DBCheck(metrics.TimedPinger{P: db}),
		ops.MigrationsCheck(db, want),
		ops.DataDirCheck(cfg.DataDir, dataDirProbeTTL),
	), nil
}

// setupObservability mounts the probes on the public engine and
// starts the ops listener (/metrics plus the probes) unless
// --metrics-listen is off. It returns the ops listener's address (nil
// when off), and an error when the listener cannot bind, so a
// misconfigured port fails startup visibly.
func setupObservability(ctx context.Context, cfg *config.Options, db *storage.DB, rest *gin.Engine, agents *core.AgentLinkService) (net.Addr, error) {
	probes, err := readinessProbes(cfg, db)
	if err != nil {
		return nil, err
	}
	api.RegisterProbeRoutes(rest, probes)

	ln, err := ops.Listen(cfg.MetricsAddr())
	if err != nil || ln == nil {
		return nil, err
	}
	reg := metrics.Register(metrics.Deps{
		Version:         update.Version,
		DB:              db,
		DBPath:          cfg.DBPath(),
		ConnectedAgents: agents.Count,
	})
	go func() {
		if err := ops.Serve(ctx, ln, ops.NewMux(reg, probes)); err != nil {
			log.L.Error("ops_listener_failed", "error", err.Error())
		}
	}()
	log.L.Info("ops_listener_ready", "listen", ln.Addr().String(),
		"paths", []string{ops.PathMetrics, ops.PathLivez, ops.PathReadyz})
	return ln.Addr(), nil
}

// pluginCatalogue admits a plugin id as a metrics label when it is a
// system plugin in bundle or a marketplace catalogue entry.
func pluginCatalogue(bundle fs.FS, catalog *corepluginpkg.Catalog) metrics.PluginCatalogue {
	return func(ctx context.Context, pluginID string) bool {
		if st, err := fs.Stat(bundle, pluginID); err == nil && st.IsDir() {
			return true
		}
		rows, err := catalog.Versions(ctx, pluginID)
		return err == nil && len(rows) > 0
	}
}

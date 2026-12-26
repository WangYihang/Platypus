package server

import (
	"context"
	"errors"
	"io/fs"
	"net"
	"os"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/api"
	"github.com/WangYihang/Platypus/internal/core"
	corepluginpkg "github.com/WangYihang/Platypus/internal/core/plugin"
	"github.com/WangYihang/Platypus/internal/drain"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/metrics"
	"github.com/WangYihang/Platypus/internal/objstore"
	"github.com/WangYihang/Platypus/internal/ops"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/telemetry"
	"github.com/WangYihang/Platypus/internal/utils/config"
	"github.com/WangYihang/Platypus/pkg/version"
)

// dataDirProbeTTL caches the data-dir writability probe so frequent
// readiness probes cannot hammer the disk.
const dataDirProbeTTL = 5 * time.Second

// readinessProbes are the /readyz checks: the database answers a
// ping, its schema is at the version this binary migrates to, and the
// data dir accepts new files and the database writes.
func readinessProbes(cfg *config.Options, db *storage.DB, objects objstore.Store, extra ...ops.Check) (*ops.Probes, error) {
	want, err := storage.ExpectedSchemaVersion()
	if err != nil {
		return nil, err
	}
	checks := []ops.Check{
		ops.DBCheck(metrics.TimedPinger{P: db}),
		ops.MigrationsCheck(db, want),
		ops.DataDirCheck(cfg.DataDir, dataDirProbeTTL),
		savingCheck(db),
	}
	if c, ok := objectsCheck(objects); ok {
		checks = append(checks, c)
	}
	return ops.NewProbes(append(checks, extra...)...), nil
}

// savingCheck is degraded while the database takes no writes: pages, terminals
// and commands work all the same then, and a server that is taken away or
// restarted loses the activity rows that wait in memory. One that starts has
// to have written something first.
func savingCheck(db *storage.DB) ops.Check {
	var wrote atomic.Bool
	return ops.Check{Name: "database_writes", Fn: func(ctx context.Context) error {
		if !wrote.Load() && db.TrySave(ctx) == nil {
			wrote.Store(true)
		}
		switch problem := db.Saving().Problem; {
		case problem == storage.SaveDiskFull:
			return ops.Degraded(errors.New("the database cannot be written: its disk is full"))
		case problem == storage.SaveReadOnly:
			return ops.Degraded(errors.New("the database cannot be written: it is read-only"))
		case problem != "", !wrote.Load():
			return ops.Degraded(errors.New("the database cannot be written"))
		}
		return nil
	}}
}

// SetupObservability mounts the probes on the public engine and starts the
// listener for /metrics and the probes, unless --metrics-listen is off. It
// returns the probes and that listener's address. A port that is taken fails the start. extra
// adds readiness checks.
func SetupObservability(ctx context.Context, cfg *config.Options, db *storage.DB, rest *gin.Engine, agents *core.AgentLinkService, objects objstore.Store, extra ...ops.Check) (*ops.Probes, net.Addr, error) {
	probes, err := readinessProbes(cfg, db, objects, extra...)
	if err != nil {
		return nil, nil, err
	}
	api.RegisterProbeRoutes(rest, probes)

	ln, err := ops.Listen(cfg.MetricsAddr())
	if err != nil || ln == nil {
		return probes, nil, err
	}
	reg := metrics.Register(metrics.Deps{
		Version:         version.Version,
		DB:              db,
		DBPath:          cfg.DBPath(),
		ConnectedAgents: agents.Count,
		More:            editionMetrics,
	})
	go func() {
		if err := ops.Serve(ctx, ln, ops.NewMux(reg, probes)); err != nil {
			log.L.Error("ops_listener_failed", "error", err.Error())
		}
	}()
	log.L.Info("ops_listener_ready", "listen", ln.Addr().String(),
		"paths", []string{ops.PathMetrics, ops.PathLivez, ops.PathReadyz, ops.PathPprof})
	return probes, ln.Addr(), nil
}

// telemetryShutdownTimeout bounds the final span flush at exit.
const telemetryShutdownTimeout = 5 * time.Second

// startTelemetry starts tracing (when OTEL_* asks for it) and the
// Pyroscope push (when --pyroscope-url is set) and returns the
// function that flushes and stops both. Invalid OTEL_* settings or a
// push that cannot start stop the server: the operator asked for it.
func startTelemetry(ctx context.Context, cfg *config.Options) (stop func(by time.Time)) {
	tracing, err := telemetry.SetupTracing(ctx, telemetry.ServiceServer, version.Version)
	if err != nil {
		log.Error("tracing: %v", err)
		os.Exit(1)
	}
	stopProfiling, err := telemetry.StartProfiling(cfg.Profiling(telemetry.ServiceServer, version.Version))
	if err != nil {
		log.Error("profiling: %v", err)
		os.Exit(1)
	}
	logExport := startLogExport(ctx)
	return func(by time.Time) {
		flushCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), telemetryShutdownTimeout)
		defer cancel()
		if !by.IsZero() {
			flushCtx, cancel = context.WithDeadline(flushCtx, by)
			defer cancel()
		}
		drain.Within(flushCtx, func(context.Context) {
			if err := stopProfiling(); err != nil {
				log.L.Warn("profiling_stop_failed", "error", err.Error())
			}
		})
		if err := tracing.Shutdown(flushCtx); err != nil {
			log.L.Warn("tracing_shutdown_failed", "error", err.Error())
		}
		log.SetExtraHandler(nil)
		if err := logExport.Shutdown(flushCtx); err != nil {
			log.L.Warn("log_export_shutdown_failed", "error", err.Error())
		}
	}
}

// startLogExport starts the OTLP log export when OTEL_* asks for it
// and makes every server line, and every line agents forward, go to
// it besides stdout. Invalid settings stop the server.
func startLogExport(ctx context.Context) *telemetry.LogExport {
	exp, err := telemetry.SetupLogExport(ctx, telemetry.ServiceServer, version.Version)
	if err != nil {
		log.Error("log export: %v", err)
		os.Exit(1)
	}
	if h := exp.Handler(); h != nil {
		log.SetExtraHandler(h)
		log.L.Info("log_export_started", "service", telemetry.ServiceServer)
	}
	return exp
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

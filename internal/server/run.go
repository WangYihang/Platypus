// Package server puts the server together: it opens what the configuration
// names, mounts every route and runs until it is told to stop.
package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/api"
	"github.com/WangYihang/Platypus/internal/backup"
	"github.com/WangYihang/Platypus/internal/checks"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/cryptobox"
	"github.com/WangYihang/Platypus/internal/ingress"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/notify"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/pki"
	"github.com/WangYihang/Platypus/internal/recording"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/utils/config"
	"github.com/WangYihang/Platypus/internal/vulnerabilities"
	"github.com/WangYihang/Platypus/pkg/version"
)

// Run runs the server until it is told to stop. cfg was checked. What
// keeps the server from starting ends the process.
func Run(cfg *config.Options) {
	env := os.Environ() // before ConfigureKEK adds the key
	// JSON to stdout, plus the rotating --log-file when one is set.
	logFileErr := log.Init(cfg.LogFileConfig())
	hostname, _ := os.Hostname()
	log.SetBaseFields(
		"service", "platypus-server",
		"version", version.Version,
		"hostname", hostname,
	)
	log.SetLevel(cfg.LogLevel)
	log.InstallDefault()
	if logFileErr != nil {
		log.L.Warn("log_file_open_failed", "path", cfg.LogFile, "error", logFileErr.Error())
	}
	if cfg.OldMeshProject != "" {
		log.L.Warn("--mesh-project (PLATYPUS_MESH_PROJECT) is now called --server-cert-project (PLATYPUS_SERVER_CERT_PROJECT); the old name will be removed in the next release")
	}
	api.SetDevMode(cfg.Dev)
	api.SetMaxRequestSize(int64(cfg.MaxRequestSize) << 20)
	log.L.Info("server_starting", "version", version.Full(),
		"data_dir", cfg.DataDir,
		"listen", cfg.Listen,
		"external_addr", cfg.ExternalAddr,
	)

	// SIGTERM starts the drain; ctx, the lifetime of the
	// server's background work (cluster heartbeat and bus, /notify, the
	// ops listener serving /readyz), ends only once the drain is done.
	sigCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	through := func() bool { return true } // that of forceStop; called behind the defers below
	defer func() { through() }()
	ctx, stopRun := context.WithCancel(context.Background())
	defer stopRun()

	// Tracing (OTEL_*) and the Pyroscope push; both off by default.
	stopTelemetry := startTelemetry(ctx, cfg)
	var flushBy time.Time // zero while nobody waits for the end
	defer func() { stopTelemetry(flushBy) }()

	// 0o700 when it is created: it has the database, the recordings and with
	// --dev the ca.kek, which decrypts the CA's key. An existing one keeps its
	// mode.
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		log.Error("create data dir %q: %v", cfg.DataDir, err)
		os.Exit(1)
	}

	// Open the persistent store before anything else that needs it
	// (enrollment, PKI, install tokens). Distributor / REST / agent
	// all share the same handle.
	db, err := openStorage(ctx, cfg)
	if err != nil {
		log.Error("%v", err)
		os.Exit(1)
	}
	log.Success("Storage: %s", storageLabel(db, cfg))
	logStartupDefaults(cfg)
	startGeo(ctx, cfg)

	// KEK source policy lives in config.Options.Check; by now one of
	// --ca-kek(-file), --ca-kek-generate or --dev is known to be set.
	if err := ConfigureKEK(cfg); err != nil {
		log.Error("CA key-encryption-key: %v", err)
		os.Exit(1)
	}

	// The system user and the default project come first: the server's own
	// certificate (openIngress → pki.EnsureCA) writes rows that refer to them.
	systemUserID, err := storage.EnsureSystemUser(ctx, db)
	if err != nil {
		log.Error("seed system user: %v", err)
		os.Exit(1)
	}
	if _, err := storage.EnsureDefaultProject(ctx, db, systemUserID); err != nil {
		log.Error("seed default project: %v", err)
		os.Exit(1)
	}
	if err := provisionBootstrap(ctx, cfg, db, systemUserID); err != nil {
		log.Error("bootstrap provisioning: %v", err)
		os.Exit(1)
	}

	// Close the sessions that a crashed server left open in the database, for
	// the history. Who is connected is known by AgentLinkService alone. With
	// --cluster only those of this replica and of dead ones.
	cl := NewCluster(cfg, db)
	cl.StartBus(ctx)
	warnUnclustered(ctx, cfg, db)
	if n, err := cl.closeAuditTails(ctx, db); err != nil {
		log.L.Warn("historical_session_audit_close_failed", "error", err.Error())
	} else if n > 0 {
		log.L.Info("historical_session_audit_close", "rows", n,
			"hint", "previous instance exited without graceful shutdown — audit-tail disconnected_at stamps are best-effort approximations of crash time")
	}
	cl.forgetHeld(ctx, db)

	// The server's agent-link static key: generated on first start,
	// sealed at rest with the KEK, pinned by agents at install.
	linkKeys := setupLinkKeys(ctx, db)

	ingressAddr := cfg.Listen

	// pkiSvc is constructed here (rather than inside NewEngine)
	// so openIngress can issue the server's own certificate from the
	// configured project CA. NewEngine receives the same instance.
	// Agent certificates (enrollment and renewal) last --agent-cert-ttl.
	pkiSvc := pki.New(db).WithAgentCertTTL(cfg.AgentCertTTL)

	// settingsReg is the live policy-config layer: admin edits to token
	// TTLs and distributor channel / presigned_ttl take effect on the
	// next hot-path read without a restart.
	settingsReg := openSettings(ctx, db, cfg)
	removeOldSettings(ctx, settingsReg)
	api.PublicAddr = settingsReg.Address
	core.SetBootstrapInstall(cfg.BootstrapEnrollmentToken, settingsReg.Address)

	// Public listener: the server's own TLS by default, plain HTTP
	// behind a TLS-terminating proxy with --listen-plain. Install
	// commands carry the pinned link key plus, when the server's own
	// certificate needs one, an extra TLS anchor.
	ingressLn := openIngress(ctx, cfg, pkiSvc, db, settingsReg)
	core.SetInstallTrust(core.InstallTrust{
		ServerKey: func(ctx context.Context) (string, error) {
			k, err := linkKeys.Primary(ctx)
			return k.Encoded(), err
		},
		TLSCAPEM: ingressLn.installTLSCA,
	})

	core.SetSTUN(startSTUN(ctx, cfg))

	objects := openObjects(ctx, cfg)
	restores := backup.NewIncoming(cfg)
	status := &checks.List{}
	rest, agentLinkSvc, recMgr := NewEngine(ctx, cfg, db, pkiSvc, settingsReg, linkKeys, objects, cl, restores, status)
	probes, _, err := SetupObservability(ctx, cfg, db, rest, agentLinkSvc, objects, cl.dr.Check())
	if err != nil {
		log.Error("observability: %v (set --metrics-listen to another address, or off to disable)", err)
		os.Exit(1)
	}

	// Every replica re-checks the agent links it holds, the backstop
	// behind the revocations relayed at once.
	go operations.RunLinkRecheck(ctx, db, agentLinkSvc, operations.LinkRecheckInterval)

	// Singleton work runs on the elected replica only; on a
	// single server the elector always leads.
	cl.elector.Add("activity-reaper", activity.NewReaper(db, settingsReg, log.L).Run)
	cl.elector.Add("inventory-gc", inventory.NewGC(db, settingsReg, log.L).Run)
	cl.elector.Add("recording-retention", recording.NewReaper(recMgr, log.L).Run)
	cl.elector.Add("recording-packing", recMgr.RunOldPacker)
	go recMgr.RunPacker(ctx)
	allowed, _ := notify.ParseAllowed(cfg.AllowInternalAddress) // checked by config.Options.Check
	cl.elector.Add("vulnerabilities", vulnerabilities.NewUpdater(db, settingsReg, notify.NewFetchClient("", allowed, 30*time.Minute),
		filepath.Join(cfg.DataDir, "vulnerabilities"), log.L).Run)
	cl.elector.Add("inventory-scheduler", inventory.NewScheduler(db, agentLinkSvc, settingsReg, log.L).Run)
	newVersions := &releaseCheck{db: db, settings: settingsReg, releaseURL: cfg.ReleaseURL, running: version.Version, now: time.Now}
	cl.elector.Add("release-check", newVersions.Run)
	disks := ownDisks(cfg)
	cl.elector.Add("disk-watch", (&diskWatch{db: db, disks: disks.Now, now: time.Now}).Run)
	looks := &statusChecks{
		cfg: cfg, db: db, settings: settingsReg, probes: probes, disks: disks,
		cert: ingressLn.cert, replica: cl.replicaID(), running: version.Version, now: time.Now,
	}
	looks.addTo(status)
	cl.Start(ctx, rest)
	go looks.watch(ctx, status)

	httpSrv := &http.Server{
		Handler:           cl.dr.Handler(rest),
		ReadHeaderTimeout: 10 * time.Second,
		// net/http serves HTTP/2 itself on a TLS listener whose
		// NextProtos offers "h2" (ingress.DefaultProtocols).
		Protocols: ingress.HTTP1And2(),
	}
	go func() {
		if err := httpSrv.Serve(ingressLn); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("ingress: %v", err)
		}
	}()

	log.L.Info("ingress_ready",
		"listen", ingressAddr,
		"external_addr", cfg.ExternalAddr,
		"addresses", settingsReg.Addresses(ctx),
		"custom_tls", ingressLn.customCert,
		"plain_http", cfg.ListenPlain,
	)

	log.L.Info("server_running")

	operations.RecordServerEvent(context.Background(), "server.start", map[string]any{
		"version":  version.Version,
		"listen":   ingressAddr,
		"external": cfg.ExternalAddr,
		"data_dir": cfg.DataDir,
	})
	recordRestored(restores)

	reason := waitForEnd(sigCtx, restores)
	stopAt := time.Now()
	flushBy = stopAt.Add(cfg.ShutdownGrace + stopRest + stopFlushed)
	if sigCtx.Err() != nil { // nobody waits for the end before a restore
		through = forceStop(stopAt, cfg.ShutdownGrace)
	}
	log.L.Info("shutdown_draining", "grace", cfg.ShutdownGrace.String(),
		"hint", "/readyz answers 503; in-flight requests and streams get the grace to finish")

	operations.RecordServerEvent(context.Background(), "server.stop", map[string]any{
		"version": version.Version,
		"reason":  reason,
	})

	// The drain: not ready at once, no new agent links, agent
	// links handed over (to the other replicas with --cluster), and
	// in-flight requests, commands and transfers get --shutdown-grace.
	// Terminals and the like, which never finish, end at once.
	cl.dr.Begin()
	stopping{
		grace: cfg.ShutdownGrace,
		flush: activity.GetRecorder().Flush,
		drain: func(ctx context.Context) { cl.shutdown(ctx, httpSrv, cfg.ShutdownGrace) },
		steps: []func(context.Context){
			recMgr.Wait, // summaries and uploads that are under way
			func(ctx context.Context) { flushPermissionUses(ctx, db) },
			cl.waitSignIns,
			cl.Close,
		},
		log: activity.GetRecorder().CloseWithin, // server.stop and what else is waiting
	}.run(stopAt)
	stopRun()
	log.Success("Server stopped cleanly")
	finishRestore(sigCtx, db, restores, env)
}

// waitForEnd returns why the server has to stop.
func waitForEnd(signaled context.Context, restores *backup.Incoming) string {
	select {
	case <-signaled.Done():
		return "signal"
	case <-restores.Confirmed():
		return "restore"
	}
}

// openStorage opens the database and finishes what a migration leaves to
// the server.
func openStorage(ctx context.Context, cfg *config.Options) (*storage.DB, error) {
	dsn := cfg.DatabaseDSN()
	storage.WarnOpenDataDir(cfg.DataDir)
	storage.SecureSQLiteFiles(dsn)
	db, err := storage.OpenURL(dsn)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", explainOpen(cfg, err))
	}
	db.LimitConnections(cfg.DatabaseMaxConnections)
	n, err := operations.MaskStoredConfigAudits(ctx, db)
	if err != nil {
		return nil, fmt.Errorf("mask stored configuration audits: %w", err)
	}
	if n > 0 {
		log.L.Info("config_audits_masked", "results", n)
	}
	return db, nil
}

// storageLabel is a human-readable description of the opened store for the
// startup log. It never includes the DSN: a postgres:// URL carries the
// password, so Postgres is logged as just "postgres".
func storageLabel(db *storage.DB, cfg *config.Options) string {
	if db.Dialect.Name() == "postgres" {
		return "postgres"
	}
	return cfg.DBPath()
}

// ConfigureKEK tells cryptobox where the KEK is and loads it once, so that a
// bad key file fails the start and not the first use:
//
// 1. --ca-kek, --ca-kek-file: passed on in PLATYPUS_CA_KEK.
// 2. --ca-kek-generate: --ca-kek-file is created at first use.
// 3. --dev: <data-dir>/ca.kek, created if missing.
func ConfigureKEK(cfg *config.Options) error {
	switch {
	case cfg.CAKEK != "":
		_ = os.Setenv(cryptobox.EnvVar, cfg.CAKEK)
	case cfg.CAKEKGenerate && cfg.CAKEKFile != "":
		cryptobox.FilePath = cfg.CAKEKFile
		log.L.Info("ca_kek_generate", "path", cryptobox.FilePath,
			"hint", "keep this file off the data volume in production",
		)
	case cfg.Dev:
		cryptobox.FilePath = cfg.CAKEKPath()
		log.L.Warn("dev_mode_kek_fallback_enabled",
			"path", cryptobox.FilePath,
			"hint", "set --ca-kek or --ca-kek-file to keep the CA key out of the data volume",
		)
	default:
		return errors.New("no key configured; set PLATYPUS_CA_KEK or PLATYPUS_CA_KEK_FILE")
	}
	return cryptobox.Check()
}

// removeOldSettings forgets stored settings that are gone, and says so once. It
// is no reason not to start.
func removeOldSettings(ctx context.Context, reg *settings.Registry) {
	keys, err := reg.RemoveOld(ctx)
	if len(keys) > 0 {
		log.L.Warn("old_settings_removed", "settings", keys, "hint", "they had no effect and are gone since v2.8.0")
	}
	if err != nil {
		log.L.Warn("old_settings_remove_failed", "error", err.Error())
	}
}

// openSettings returns the settings, with the address of --external-addr as the
// current one if it was changed. The server starts also when that cannot be
// stored, as on a full disk: agents may use the address anyway.
func openSettings(ctx context.Context, db *storage.DB, cfg *config.Options) *settings.Registry {
	reg := settings.New(db, cfg)
	if cfg.ExternalAddrDefaulted() {
		return reg
	}
	if err := reg.ExternalAddrGiven(ctx); err != nil {
		log.L.Warn("external_addr_not_stored", "external_addr", cfg.ExternalAddr, "error", err.Error())
	}
	return reg
}

func flushPermissionUses(ctx context.Context, db *storage.DB) {
	if err := db.PermissionUses().Flush(ctx); err != nil {
		log.L.Warn("permission_uses.write_failed", "error", err.Error())
	}
}

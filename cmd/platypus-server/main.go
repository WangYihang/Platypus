// Package main is the platypus-server entrypoint.
//
// @title           Platypus API
// @version         1.0
// @description     REST API for managing agent sessions, file transfer, and tunnels.
// @description     Authenticated endpoints take a Bearer token: a session from POST /api/v1/auth/login, or a personal access token. Without a valid one they answer 401 unauthenticated.
// @description     Errors are JSON with error (text for people) and code (stable, for programs); docs/api.md lists the codes. Any route can also answer 500 internal, and one that takes a body 413 too_large or 408 request_timeout.
// @BasePath        /
// @securityDefinitions.apikey BearerAuth
// @in   header
// @name Authorization
// @description Value should be "Bearer <token>": a session token from POST /api/v1/auth/login, or a personal access token.
package main

import (
	"cmp"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/alecthomas/kong"
	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/alerts"
	"github.com/WangYihang/Platypus/internal/api"
	"github.com/WangYihang/Platypus/internal/app"
	"github.com/WangYihang/Platypus/internal/authn"
	"github.com/WangYihang/Platypus/internal/changes"
	"github.com/WangYihang/Platypus/internal/core"
	corepluginpkg "github.com/WangYihang/Platypus/internal/core/plugin"
	"github.com/WangYihang/Platypus/internal/cryptobox"
	"github.com/WangYihang/Platypus/internal/enrollment"
	"github.com/WangYihang/Platypus/internal/ingress"
	"github.com/WangYihang/Platypus/internal/inspections"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/linkkey"
	"github.com/WangYihang/Platypus/internal/llm"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/logingest"
	"github.com/WangYihang/Platypus/internal/mcpserver"
	"github.com/WangYihang/Platypus/internal/mesh"
	"github.com/WangYihang/Platypus/internal/metrics"
	"github.com/WangYihang/Platypus/internal/notify"
	"github.com/WangYihang/Platypus/internal/objstore"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/pki"
	"github.com/WangYihang/Platypus/internal/pluginindex"
	"github.com/WangYihang/Platypus/internal/recording"
	"github.com/WangYihang/Platypus/internal/resumable"
	"github.com/WangYihang/Platypus/internal/server/sysplugins"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/utils/config"
	"github.com/WangYihang/Platypus/internal/webui"
	"github.com/WangYihang/Platypus/pkg/version"

	// Registers the API description that the swagger UI handler in
	// internal/api looks up by name.
	_ "github.com/WangYihang/Platypus/docs"
)

// shutdownSlack is added to --shutdown-grace for the steps after the
// drain (recording summaries, leaving the cluster) before giving up.
const shutdownSlack = 10 * time.Second

func main() {
	cli, command := parseFlags()
	cfg := &cli.Options
	if code, ok := runSubcommand(cli, command); ok {
		os.Exit(code)
	}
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
	api.SetDevMode(cfg.Dev)
	api.SetMaxRequestSize(int64(cfg.MaxRequestSize) << 20)
	log.L.Info("server_starting", "version", version.Version,
		"data_dir", cfg.DataDir,
		"listen", cfg.Listen,
		"external_addr", cfg.ExternalAddr,
	)

	core.Ctx = app.New(cfg)

	// SIGTERM starts the drain (#438); ctx, the lifetime of the
	// server's background work (cluster heartbeat and bus, /notify, the
	// ops listener serving /readyz), ends only once the drain is done.
	sigCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, stopRun := context.WithCancel(context.Background())
	defer stopRun()

	// Tracing (OTEL_*) and the Pyroscope push; both off by default.
	stopTelemetry := startTelemetry(ctx, cfg)
	defer stopTelemetry()

	// Ensure data_dir exists before any subsystem touches files inside
	// it. Auto-creation here (rather than failing at first Open) keeps
	// the "drop a binary on a fresh box" experience close to one-step.
	//
	// 0o700: this holds the sqlite DB, terminal recordings, and — in
	// dev mode — ca.kek, which decrypts the project CA key. ca.kek is
	// written 0600 on its own, but the directory was 0755, so every
	// other file in here was only as private as whatever mode its
	// writer happened to pick. Denying traversal to other local users
	// covers all of them at once. An existing data dir keeps its
	// current mode; MkdirAll only applies this on creation.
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
	core.Ctx.Storage = db
	log.Success("Storage: %s", storageLabel(db, cfg))
	logStartupDefaults(cfg)
	startGeo(ctx, cfg)

	// KEK source policy lives in config.Options.Check; by now one of
	// --ca-kek(-file), --ca-kek-generate or --dev is known to be set.
	if err := configureKEK(cfg); err != nil {
		log.Error("CA key-encryption-key: %v", err)
		os.Exit(1)
	}

	// Seed the "system" pseudo-user and the "default" project before
	// anything touches FKs that point at them. Mesh's server-self-issue
	// flow (tryStartServerMesh → pki.EnsureCA) writes project_ca rows
	// whose project_id + created_by_user FKs require both of these
	// rows to exist. Idempotent on every boot; the admin bootstrap
	// path in handler_auth_v1 still runs its own GetBySlug guard.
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
	core.SetBootstrapInstall(cfg.BootstrapEnrollmentToken, cfg.ExternalAddr)

	// Audit-tail close: stamp disconnected_at on any sessions row a
	// previous instance left open. This is NOT a presence-state
	// repair — live presence lives exclusively in
	// core.AgentLinkService and the sessions handler intersects
	// against it on every read. The sweep just stops historical
	// queries from seeing eternally-open audit windows for links the
	// previous server never got to close (SIGKILL, OOM, etc.).
	//
	// With --cluster only this replica's rows and those of dead
	// replicas are closed: the others' links are live (#425).
	cl := setupCluster(cfg, db)
	cl.startBus(ctx)
	warnUnclustered(ctx, cfg, db)
	if n, err := cl.closeAuditTails(ctx, db); err != nil {
		log.L.Warn("historical_session_audit_close_failed", "error", err.Error())
	} else if n > 0 {
		log.L.Info("historical_session_audit_close", "rows", n,
			"hint", "previous instance exited without graceful shutdown — audit-tail disconnected_at stamps are best-effort approximations of crash time")
	}
	cl.forgetTunnels(ctx, db)

	// The server's agent-link static key: generated on first start,
	// sealed at rest with the KEK, pinned by agents at install.
	linkKeys := setupLinkKeys(ctx, db)

	ingressAddr := cfg.Listen
	publicAddr := cfg.ExternalAddr
	api.PublicAddr = publicAddr

	// pkiSvc is constructed here (rather than inside buildRESTEngine)
	// so the mesh bring-up below can self-issue the server's leaf
	// cert against the configured project CA. buildRESTEngine
	// receives the same instance. Agent certificates (enrollment and
	// renewal) last --agent-cert-ttl.
	pkiSvc := pki.New(db).WithAgentCertTTL(cfg.AgentCertTTL)

	// settingsReg is the live policy-config layer. Built up front so
	// the mesh Node (below) and the REST engine can both attach to
	// the same instance — admin edits to mesh.discovery_lan /
	// discovery_interval_seconds, token TTLs, and distributor
	// channel / presigned_ttl take effect on the next hot-path read
	// without a restart.
	settingsReg := settings.New(db, cfg)

	// The mesh runs when an admin turned it on (mesh.enabled, #569):
	// without a node there is no mesh route and no mDNS. On any wiring
	// failure it is skipped with an error log; server startup never
	// aborts over it.
	var meshNode *mesh.Node
	if node := startMeshIfEnabled(ctx, db, pkiSvc, cfg, publicAddr, settingsReg); node != nil {
		core.Ctx.Mesh = node
		meshNode = node
	}

	// Public listener: the server's own TLS by default, plain HTTP
	// behind a TLS-terminating proxy with --listen-plain. Install
	// commands carry the pinned link key plus, when the server's own
	// certificate needs one, an extra TLS anchor.
	ingressLn := openIngress(ctx, cfg, pkiSvc, db)
	core.SetInstallTrust(core.InstallTrust{
		ServerKey: func(ctx context.Context) (string, error) {
			k, err := linkKeys.Primary(ctx)
			return k.Encoded(), err
		},
		TLSCAPEM: ingressLn.installTLSCA,
	})

	objects := openObjects(ctx, cfg)
	rest, agentLinkSvc, recMgr := buildRESTEngine(ctx, cfg, db, pkiSvc, settingsReg, meshNode, linkKeys, objects, cl)
	if _, err := setupObservability(ctx, cfg, db, rest, agentLinkSvc, objects, cl.dr.Check()); err != nil {
		log.Error("observability: %v (set --metrics-listen to another address, or off to disable)", err)
		os.Exit(1)
	}

	// Every replica re-checks the agent links it holds, the backstop
	// behind the revocations relayed at once.
	go operations.RunLinkRecheck(ctx, db, agentLinkSvc, operations.LinkRecheckInterval)

	// Singleton work runs on the elected replica only (#425); on a
	// single server the elector always leads.
	cl.elector.Add("activity-reaper", activity.NewReaper(db, settingsReg, log.L).Run)
	cl.elector.Add("inventory-gc", inventory.NewGC(db, settingsReg, log.L).Run)
	cl.elector.Add("recording-retention", recording.NewReaper(recMgr, log.L).Run)
	cl.elector.Add("inventory-scheduler", inventory.NewScheduler(db, agentLinkSvc, settingsReg, log.L).Run)
	cl.start(ctx, rest)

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
		"external_addr", publicAddr,
		"custom_tls", ingressLn.customCert,
		"plain_http", cfg.ListenPlain,
	)

	log.L.Info("server_running")

	operations.RecordServerEvent(context.Background(), "server.start", map[string]any{
		"version":      version.Version,
		"listen":       ingressAddr,
		"external":     publicAddr,
		"data_dir":     cfg.DataDir,
		"mesh_enabled": meshNode != nil,
	})

	<-sigCtx.Done()
	log.L.Info("shutdown_draining", "grace", cfg.ShutdownGrace.String(),
		"hint", "/readyz answers 503; in-flight requests and streams get the grace to finish")

	operations.RecordServerEvent(context.Background(), "server.stop", map[string]any{
		"version": version.Version,
		"reason":  "signal",
	})

	// The drain (#438): not ready at once, no new agent links, agent
	// links handed over (to the other replicas with --cluster), and
	// in-flight requests, terminals and transfers get --shutdown-grace
	// before what is left is closed with a "connection moved" reason.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownGrace+drainSpread+shutdownSlack)
	defer cancel()
	cl.shutdown(shutdownCtx, httpSrv, cfg.ShutdownGrace)

	// Drain in-flight recording summarisers. They run on their own
	// background contexts (a request-scoped one would be cancelled
	// before the LLM answers), so without this the process could exit
	// with a summary half-written.
	recMgr.Wait()
	cl.close(shutdownCtx)
	stopRun()
	log.Success("Server stopped cleanly")
}

// serverCLI is the kong command tree: the server options at the top
// level (shared by every command) plus the subcommands. With no
// command the server runs, so existing invocations keep working.
type serverCLI struct {
	config.Options

	Version kong.VersionFlag `help:"Print the version and exit."`

	Serve     struct{}       `cmd:"" default:"1" help:"Run the server (the default when no command is given)."`
	ConfigCmd configCmd      `cmd:"" name:"config" help:"Inspect the configuration."`
	LinkKey   linkKeyCmd     `cmd:"" name:"link-key" help:"Show or rotate the server's agent-link key."`
	Install   installCmd     `cmd:"" name:"install" help:"Install this binary as a systemd service (Linux) and start it."`
	Health    healthcheckCmd `cmd:"" name:"healthcheck" help:"Probe the running server's /readyz; exit 0 when ready (for container healthchecks)."`
	PreStop   preStopCmd     `cmd:"" name:"pre-stop" help:"Sleep before shutdown so load balancers stop routing here (a Kubernetes preStop hook for images without a shell)."`
	Objects   objectsCmd     `cmd:"" name:"objects" help:"Manage the object store (recordings, agent binaries, plugin artefacts)."`
	DB        dbCmd          `cmd:"" name:"db" help:"Offline database maintenance (e.g. migrate SQLite to PostgreSQL)."`
}

type configCmd struct {
	Print struct{} `cmd:"" help:"Print the effective configuration as YAML, secrets redacted, then validate it."`
}

// openStorage opens the database and finishes what a migration leaves to
// the server.
func openStorage(ctx context.Context, cfg *config.Options) (*storage.DB, error) {
	dsn := cfg.DatabaseDSN()
	storage.WarnOpenDataDir(cfg.DataDir)
	storage.SecureSQLiteFiles(dsn)
	db, err := storage.OpenURL(dsn)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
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

// parseFlags reads CLI flags, env vars and the optional config file
// into a config.Options, resolves *_FILE secrets and derived
// defaults, and exits cleanly on --help or --version. It returns the
// selected command ("serve" or "config print"). For serve the options
// are also validated; config print validates after printing so an
// operator can see what the server would have used.
func parseFlags() (*serverCLI, string) {
	var cli serverCLI
	parser, err := config.NewParser(&cli,
		kong.Name("platypus-server"),
		kong.Description("Platypus host management hub. Configure via flags, PLATYPUS_* env vars or a YAML file (--config); see docs/configuration.md."),
		kong.Vars{"version": version.Version},
		kong.UsageOnError(),
	)
	if err != nil {
		fmt.Fprintln(os.Stderr, "platypus-server:", err)
		os.Exit(1)
	}
	kctx, err := parser.Parse(os.Args[1:])
	var fileErr *config.FileError
	if errors.As(err, &fileErr) {
		exitConfigError(fileErr)
	}
	parser.FatalIfErrorf(err)
	if err := cli.Resolve(); err != nil {
		exitConfigError(err)
	}
	command := kctx.Command()
	// config print and healthcheck validate on their own terms; the offline
	// db maintenance commands take their databases on the flags and do not
	// need the full server configuration (KEK, external-addr, …) to be valid.
	if command != "config print" && command != "healthcheck" && command != "pre-stop" && command != "objects migrate" &&
		!strings.HasPrefix(command, "db ") {
		if err := cli.Check(); err != nil {
			exitConfigError(err)
		}
	}
	return &cli, command
}

// exitConfigError reports a configuration error without the --help
// dump kong would add, so the actionable message stays visible.
func exitConfigError(err error) {
	fmt.Fprintln(os.Stderr, "platypus-server: error:", err)
	os.Exit(1)
}

// runConfigPrint implements `platypus-server config print` and returns
// the process exit code.
func runConfigPrint(cfg *config.Options) int {
	if err := config.Print(os.Stdout, cfg); err != nil {
		fmt.Fprintln(os.Stderr, "platypus-server: error:", err)
		return 1
	}
	if err := cfg.Check(); err != nil {
		fmt.Fprintln(os.Stderr, "platypus-server: error:", err)
		return 1
	}
	return 0
}

// configureKEK points cryptobox at the KEK source chosen by the
// configuration and loads it once, so a bad or unwritable key file
// fails at startup rather than at the first seal.
//
//  1. --ca-kek / --ca-kek-file: the value is exported to
//     PLATYPUS_CA_KEK, which cryptobox reads at use time.
//  2. --ca-kek-generate: cryptobox creates --ca-kek-file on first use.
//  3. --dev: cryptobox uses (or creates) <data-dir>/ca.kek.
func configureKEK(cfg *config.Options) error {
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

// openPluginCatalog wires the marketplace catalog and the client that
// fetches what it lists: server-side mirror of the platypus-plugins
// git index repo. --plugin-index / PLATYPUS_PLUGIN_INDEX names the
// index; empty means "no index configured", which keeps the REST
// endpoints alive (returning empty results) so a fresh deployment
// doesn't 500 on Marketplace tab loads. docker-compose sets it to
// the file:// bundle its publisher sidecar writes under the data
// volume; --dev auto-detects that bundle (see resolvePluginIndex).
func openPluginCatalog(ctx context.Context, cfg *config.Options, db *storage.DB, settingsReg *settings.Registry, indexURL string, systemBundle fs.FS) (*corepluginpkg.Catalog, *http.Client) {
	allowed, _ := notify.ParseAllowed(cfg.AllowInternalAddress) // checked by config.Options.Check
	pluginHTTP := notify.NewFetchClient(cmp.Or(indexURL, pluginindex.Address()), allowed, 90*time.Second)
	systemKey, _ := fs.ReadFile(systemBundle, "publisher.pub") // reported where it is used
	pluginCatalog := corepluginpkg.New(db.DB, indexURL).WithHTTPClient(pluginHTTP).WithSystemKey(systemKey).
		WithOfficial(pluginindex.Address(), settingsReg.PluginsOfficialIndex)
	// Before the first request: keys that a previous index listed are not
	// trusted any more.
	if err := pluginCatalog.DropOthers(ctx); err != nil {
		log.Error("%v", err)
		os.Exit(1)
	}
	// Nor those of the official index, once it is turned off.
	settingsReg.OnChange(func(key string) {
		if key != settings.KeyPluginsOfficialIndex {
			return
		}
		if err := pluginCatalog.DropOthers(ctx); err != nil {
			log.Error("%v", err)
		}
	})
	return pluginCatalog, pluginHTTP
}

// resolvePluginIndex returns the marketplace index URL: --plugin-index
// when set, otherwise (--dev only) a file:// URL for the bundle the
// compose publisher sidecar drops under <data-dir>.
func resolvePluginIndex(cfg *config.Options) string {
	if cfg.PluginIndex != "" || !cfg.Dev {
		return cfg.PluginIndex
	}
	bundle := filepath.Join(cfg.DataDir, "plugin-marketplace", "index.json")
	if _, err := os.Stat(bundle); err != nil {
		return ""
	}
	url := "file://" + bundle
	log.Info("dev_marketplace_bundle_detected index_url=%s", url)
	return url
}

// fileExists is a tiny test seam that returns true when path exists
// and is readable as a regular file. Used by the cert.pem / key.pem
// file-convention probes during startup.
func fileExists(path string) bool {
	if path == "" {
		return false
	}
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	return info.Mode().IsRegular()
}

// fileExistsDir returns true when path is a directory. Used to gate
// the distributor wiring on the presence of a populated
// <data_dir>/releases tree.
func fileExistsDir(path string) bool {
	if path == "" {
		return false
	}
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	return info.IsDir()
}

// startHostPresenceNotifications wires the Feishu host online/offline
// notifier. It runs only on the elected leader so a multi-replica
// deployment sends one message per transition.
func startHostPresenceNotifications(cfg *config.Options, db *storage.DB, cl *clusterRuntime) {
	if cfg.FeishuWebhook == "" {
		return
	}
	feishu := notify.NewFeishuWebhook(cfg.FeishuWebhook, cfg.FeishuWebhookSecret, nil)
	monitor, err := notify.NewHostPresenceMonitor(db, feishu, notify.HostPresenceConfig{
		WebURL:        cfg.WebURL,
		TitleTemplate: cfg.NotifyTitleTemplate,
		BodyTemplate:  cfg.NotifyBodyTemplate,
	})
	if err != nil {
		log.L.Error("feishu_host_notifications_disabled", "error", err.Error())
		return
	}
	cl.elector.Add("feishu-host-presence", monitor.Run)
	log.L.Info("feishu_host_notifications_enabled",
		"events", []string{notify.EventHostOnline, notify.EventHostOffline},
		"web_url", cfg.WebURL)
}

// newAlertChannels builds the sender of alert channels. config.Options.Check
// has checked the settings.
func newAlertChannels(cfg *config.Options, db *storage.DB) *alerts.Channels {
	allowed, _ := notify.ParseAllowed(cfg.AllowInternalAddress)
	proxies, _ := notify.ParseProxies(cfg.AlertChannelProxy)
	channels := alerts.NewChannels(db, notify.NewWebhookClient(allowed), cfg.WebURL, log.L)
	channels.Proxies, channels.ServerBot, channels.TelegramAPI = proxies, cfg.FeishuWebhook, cfg.TelegramAPIURL
	channels.SMTP, channels.MailsPerHour = cfg.SMTP(), cfg.SMTPHourlyLimit
	if channels.SMTP != nil && channels.SMTP.TLS == notify.SMTPNoTLS {
		log.L.Warn("smtp_without_tls", "address", channels.SMTP.Address, "hint", "mails can be read on the way to the mail server; --smtp-tls=starttls or implicit encrypts them")
	}
	if len(proxies) > 0 {
		log.L.Info("alert_channel_proxy_enabled", "channels", proxies.String())
	} else if len(allowed.Names) > 0 {
		log.L.Warn("allow_internal_address_names_unused", "names", allowed.Names,
			"hint", "a host name in "+notify.AllowFlag+" does nothing without "+notify.ProxyFlag+"; allow the address instead")
	}
	return channels
}

// registerMCP mounts /api/v1/mcp unless --mcp-enabled=false (#440), and
// what the page that connects AI agents asks for (#550).
func registerMCP(rest *gin.Engine, cfg *config.Options, links *core.AgentLinkService, reg *settings.Registry, rbac *api.RBAC) {
	opts := mcpserver.Options{
		AllowExec: cfg.MCPAllowExec, AllowActions: cfg.MCPAllowActions, AllowSecretValues: cfg.MCPAllowSecretValues,
		Version: version.Version,
	}
	offer := api.MCPOffer{Enabled: cfg.MCPEnabled, Options: opts, CAPEM: core.TLSCAPEM()}
	if cfg.WebURL != cfg.DefaultWebURL() {
		// Another address than the server's own has another certificate:
		// that of the proxy in front.
		offer.URL, offer.CAPEM = cfg.WebURL, ""
	}
	api.RegisterMCPInfoRoute(rest, rbac, offer)
	if cfg.MCPEnabled {
		api.RegisterMCPRoutes(rest, links, rbac, reg, opts)
	}
}

// changesKey is the key for what is known of the inventory (#453); without
// one no changes are recorded.
func changesKey() changes.Key {
	key, err := changes.NewKey()
	if err != nil {
		log.L.Warn("inventory_changes_off", "error", err.Error())
	}
	return key
}

func buildRESTEngine(ctx context.Context, cfg *config.Options, db *storage.DB, pkiSvc *pki.Service, settingsReg *settings.Registry, meshNode *mesh.Node, linkKeys *linkkey.Store, objects objstore.Store, cl *clusterRuntime) (*gin.Engine, *core.AgentLinkService, *recording.Manager) {
	rest := api.CreateRESTfulAPIServer()
	if err := api.SetTrustedProxies(rest, cfg.TrustedProxies); err != nil {
		log.Error("--trusted-proxy: %v", err)
		os.Exit(1)
	}

	auth := api.NewAuth()

	// optoken cache + verifier: the hot-path reader for every opaque
	// bearer the server accepts (pst_ user sessions, aat_ AI agent
	// tokens). 4096 entries × 30s TTL bounds memory and keeps the
	// missed-revoke damage window short. The verifier is the SOLE
	// authenticator after the JWT pair was retired in Phase 2.
	authTokenCache := optoken.NewCache(4096, 30*time.Second)
	tokenVerifier := api.NewTokenVerifier(db, authTokenCache)
	cl.sharedTickets(auth, db)
	auth.SetOpaqueVerifier(tokenVerifier)

	auth.RefuseLegacyAfterBootstrap(db)
	authH := api.NewAuthHandler(db, tokenVerifier, auth.GetSecret()).
		OnBootstrapped(func() { removeBootstrapSecret(cfg) })
	cl.sharedLogins(authH, db)
	// Every user-level revocation (admin password reset, role change,
	// user delete) clears that user's cached tokens before the
	// response goes out (#439).
	usersH := api.NewUsersHandler(db).WithUserChangeHook(tokenVerifier.InvalidateUser)
	// Agent log forwarding (#418): agents' and plugins' lines land in
	// the server's own log stream and a per-host recent window; a
	// project's forwarding level is pushed to its agents on change.
	logHub := logingest.New(logingest.Options{}, nil)
	tunnels := operations.NewTunnels(db, cl.links, settingsReg)
	projectsH := api.NewProjectsHandler(db).WithLogForwardNotifier(api.RelayLogLevel(cl.bus, logHub.SetProjectLevel)).WithTunnels(tunnels)

	// Agent link service registers live v2 agents by agent_id; every
	// downstream handler that needs to reach an agent (sessionsH's
	// dispatch, terminal, file REST, RPC REST) looks it up here.
	agentLinkSvc := cl.links
	hostsH := api.NewHostsHandler(db).WithAgentLinks(agentLinkSvc).WithSettings(settingsReg)
	sessionsH := api.NewSessionsV2Handler(agentLinkSvc)

	enrollSvc := enrollment.New(db).WithPKI(pkiSvc).WithSettings(settingsReg)
	enrollTokensH := api.NewEnrollmentTokensHandler(db, enrollSvc)
	enrollPresetsH := api.NewEnrollmentPresetsHandler(db)
	projectSecretsH := api.NewProjectSecretsHandler(db)
	accountPATH := api.NewAccountPATHandler(db, tokenVerifier)
	adminRolesH := api.NewAdminRolesHandler(db).WithRoleChangeHook(tokenVerifier.InvalidateRole)

	// /api/v1/install/<token> and /v1/manifest/* now live on the same
	// gin engine — no dedicated distributor port. distributorBase is
	// the public HTTPS origin the server is reachable at so
	// admin-minted install links copy straight into `curl -k ... | sh`.
	distributorBase := "https://" + api.PublicAddr
	allowAgentHost := agentHostAllowlist(cfg)
	installH := api.NewInstallTokensHandler(db, enrollSvc, distributorBase).WithAllowedHosts(allowAgentHost)
	enrollV2H := api.NewEnrollV2Handler(enrollSvc, pkiSvc, linkKeys.Resolve).
		WithAllowedHosts(allowAgentHost).
		WithDB(db).
		WithApprovalPolicy(settingsReg)

	// systemBundle resolves to <data-dir>/system-plugins/ when the
	// operator has staged their own override (publisher.pub at the
	// directory root is the trip-wire), otherwise the server binary's
	// embedded prebuilt tree. Both reconcile + install_system + the
	// wizard picker share the same fs.FS so they all see the same
	// catalog.
	// An override signed with another publisher key is refused unless
	// --system-plugins-custom-key is set.
	systemBundle, err := sysplugins.Resolve(cfg.DataDir, cfg.SystemPluginsCustomKey)
	if err != nil {
		log.Error("%v", err)
		os.Exit(1)
	}

	// Shared CA-pool cache: the agent link (one project CA per connect)
	// and the mesh link (all project CAs) both resolve trust through it,
	// so a CA is parsed once per write, not once per connect / handshake.
	caPool := api.NewCAPool(db)

	// v2 agent link handler: yamux over a Noise channel inside the
	// WebSocket, the agent authenticated by its project-CA certificate
	// inside the handshake. agentLinkSvc was constructed upstream
	// because SessionsV2Handler also depends on it for
	// project-dispatch.
	agentLinkH := api.NewAgentLinkHandler(agentLinkSvc, caPool.ProjectCAFn(), linkKeys.Resolve).
		WithAllowedHosts(allowAgentHost).
		WithAnnouncedKeys(linkKeys.Live).
		WithDB(db).
		WithSystemBundle(systemBundle).
		WithLogHub(logHub).
		WithMetricsHub(cl.wireMetrics(ctx, db, settingsReg)).
		WithPKI(pkiSvc)
	activitiesH := api.NewActivitiesHandler(db)
	caH := api.NewCAHandler(db, pkiSvc).WithAgentLinks(agentLinkSvc)
	topologyH := api.NewTopologyHandler(db).WithAgentLinks(agentLinkSvc, settingsReg)
	rbac := api.NewRBAC(db, tokenVerifier)

	activityRec := activity.New(db)
	activity.SetRecorder(activityRec)
	core.SetEnrollment(enrollSvc)

	// Distributor (manifest + installer): agent binaries come from
	// <data_dir>/releases/ when an operator (or `task release:dev`)
	// populated it, else from the container image, else from the
	// binaries embedded in a "full" build,
	// else lazily from the official GitHub Release of this version.
	// See agent_releases.go.
	registerDistributor(rest, cfg, settingsReg, objects)

	// /notify: every event is delivered only to connections allowed
	// to see it, and a socket follows its session (closed on logout
	// or revocation, current role on each event) (#437).
	notifyHub := api.NewNotifyHub(api.NotifyVisibility(db), tokenVerifier.Refresh)
	tokenVerifier.OnInvalidate(notifyHub.ForgetToken)
	tokenVerifier.OnInvalidateUser(notifyHub.ForgetUser)
	api.RecheckTunnels(tunnels, tokenVerifier, settingsReg)
	go notifyHub.Run(ctx)
	go func() { // a draining server closes /notify once its grace ends (#438)
		<-cl.dr.Expired()
		notifyHub.CloseMoved()
	}()
	api.RegisterWebSocketRoutes(rest, auth, notifyHub)
	api.RegisterV1Routes(rest, auth)
	api.RegisterV1AuthRoutes(rest, authH, usersH, rbac)
	api.RegisterV1ProjectsRoutes(rest, projectsH, rbac)
	api.RegisterV1HostsRoutes(rest, hostsH, rbac)
	hostLogsH := api.NewHostLogsHandler(db, logHub)
	api.RegisterV1HostLogsRoutes(rest, hostLogsH, rbac)
	api.RegisterV1ConfigAuditRoutes(rest, hostsH, rbac)

	// Resumable plugin jobs (#404): the runner drives segmented plugin
	// work in the background and fires schedules; ConfigAudit results
	// land in host_config_audits when a job completes.
	resumableInv := resumable.NewRPCInvoker(agentLinkSvc)
	resumableRunner := resumable.New(db, resumableInv, resumableInv,
		resumable.WithLogger(log.L),
		api.ResumableRelay(cl.bus),
		resumable.WithConfig(resumable.Config{DefaultPause: cfg.ResumablePause}))
	resumableRunner.RegisterCompletionHook(resumable.ConfigAuditPluginID, resumable.ConfigAuditMethod,
		operations.ConfigAuditCompletionHook(db))
	hostsH.WithHostJobs(resumableRunner)
	// Wake an agent's waiting jobs the moment its link reconnects (#432).
	agentLinkH.WithAgentConnectHook(resumableRunner.WakeAgent)
	// Each firing of a schedule starts its jobs through the start
	// operation as the schedule's creator, so it is authorized again
	// (#441): a creator who lost access gets the schedule disabled.
	resumableRunner.SetScheduledStart(operations.New(operations.Deps{DB: db, Resumable: resumableRunner}).ScheduledStart)
	cl.elector.Add("resumable-runner", resumableRunner.Run)
	startHostPresenceNotifications(cfg, db, cl)
	api.RegisterV1ResumableJobRoutes(rest, api.NewResumableJobsHandler(db, resumableRunner), rbac)
	api.RegisterV1SecurityFindingsRoutes(rest, api.NewSecurityFindingsHandler(db), rbac)
	alertsChanged := api.AlertsNotifier(notifyHub)
	channels := newAlertChannels(cfg, db)
	channels.OnChange = alertsChanged
	cl.elector.Add("alert-channels", channels.Run)
	api.RegisterV1AlertRoutes(rest, db, rbac, alertsChanged, channels)
	alertEngine := alerts.NewEngine(db, log.L)
	alertEngine.OnChange = alertsChanged
	alertEngine.UsageEvery = settingsReg.MetricsInterval
	alertEngine.ItemKey = changesKey()
	cl.elector.Add("alerts", alertEngine.Run)
	inspectionsChanged := api.InspectionsNotifier(notifyHub)
	inspectionRunner := inspections.NewRunner(db, log.L)
	inspectionRunner.OnChange = inspectionsChanged
	cl.elector.Add("inspections", inspectionRunner.Run)
	api.RegisterV1InspectionRoutes(rest, db, rbac, inspectionsChanged)
	api.RegisterV1ProjectSessionsRoutes(rest, sessionsH, rbac)
	api.RegisterV1EnrollmentTokenRoutes(rest, enrollTokensH, rbac)
	api.RegisterV1EnrollmentPresetRoutes(rest, enrollPresetsH, rbac)
	api.RegisterV1ProjectSecretRoutes(rest, projectSecretsH, rbac)
	api.RegisterV1AccountPATRoutes(rest, accountPATH, rbac)
	api.RegisterV1AdminRolesRoutes(rest, adminRolesH, rbac)
	api.RegisterV1InstallTokenRoutes(rest, installH, rbac)
	api.RegisterV1SystemPluginsRoutes(rest, api.NewSystemPluginsHandler(systemBundle), rbac)
	api.RegisterV2AgentEnrollRoute(rest, enrollV2H)
	api.RegisterV2AgentLinkRoute(rest, agentLinkH)
	api.RegisterV1AgentUpgradeRoutes(rest, api.NewAgentUpgradeHandler(agentLinkSvc), rbac)
	// Bulk commands, agent upgrades and bulk plugin installs share one
	// runner (#533).
	bulkTasks := cl.wireBulkTasks(api.RegisterV2BulkRPCRoutes(rest, agentLinkSvc, rbac), notifyHub, objects)
	api.RegisterV1FleetUpgradeRoutes(rest, api.NewFleetUpgradesHandler(db, agentLinkSvc).WithBulkTasks(bulkTasks), rbac)

	pluginIndexURL := resolvePluginIndex(cfg)
	pluginCatalog, pluginHTTP := openPluginCatalog(ctx, cfg, db, settingsReg, pluginIndexURL, systemBundle)
	metrics.SetPluginCatalogue(pluginCatalogue(systemBundle, pluginCatalog))

	// Periodic refresh worker. Pulls indexURL on a tick so the
	// operator UI's Marketplace tab doesn't sit on stale rows
	// indefinitely between manual Refresh clicks. 0 or negative
	// --plugin-index-refresh-interval turns the refresh off; manual
	// REST refresh keeps working.
	cl.elector.Add("plugin-index-refresh", func(ctx context.Context) {
		pluginCatalog.RefreshLoop(ctx, cfg.PluginIndexRefreshInterval)
	})

	// install_marketplace endpoint needs the catalog to look up
	// per-version artefact URLs + the publisher pubkey, plus an HTTP
	// fetcher for the URLs themselves. WithMarketplace decorates the
	// handler so the existing inline-source install endpoint keeps
	// working with or without the catalog (returns 503 when catalog
	// is unconfigured).
	pluginsHandler := api.NewAgentPluginsHandler(agentLinkSvc).
		WithArtefactCache(objects).
		WithMarketplace(
			api.CatalogFunc(func(ctx context.Context, pluginID, version string) (api.MarketplaceRow, bool, error) {
				row, ok, err := pluginCatalog.Get(ctx, pluginID, version)
				if err != nil || !ok {
					return api.MarketplaceRow{}, ok, err
				}
				return api.MarketplaceRow{
					PluginID:          row.PluginID,
					Version:           row.Version,
					PublisherKeyID:    row.PublisherKeyID,
					PublisherPubkey:   row.PublisherPubkey,
					WasmURL:           row.WasmURL,
					SignatureURL:      row.SignatureURL,
					ManifestURL:       row.ManifestURL,
					WasmSHA256Hex:     row.WasmSHA256Hex,
					ManifestSHA256Hex: row.ManifestSHA256Hex,
				}, true, nil
			}),
			api.NewHTTPArtefactFetcher(pluginHTTP, pluginIndexURL),
		).
		// System bundle: per-host plugin install for the wasm
		// system plugins. Resolved above to either the operator's
		// staged tree under <data-dir>/system-plugins/ or the server
		// binary's prebuilt embed.FS, so this is never nil and the
		// install_system endpoint is always usable.
		WithSystemBundle(systemBundle).
		WithBulkTasks(bulkTasks)
	api.RegisterV1AgentPluginRoutes(rest, pluginsHandler, rbac)
	api.RegisterV1PluginPublisherRoutes(rest, rbac)
	api.RegisterV1MarketplaceRoutes(rest, api.NewMarketplaceHandler(pluginCatalog), rbac)
	if meshNode != nil {
		// Inbound peers chain to the mesh project's CA only; the node's
		// VerifyPeer then refuses certificates not issued here or revoked.
		meshLinkH := mesh.NewLinkHandler(meshNode, mesh.CertPoolFn(caPool.ProjectPoolFn(meshNode.ProjectID())))
		rest.GET(mesh.LinkPath, gin.WrapH(meshLinkH))
	}

	// Terminal session recording: every operator shell is mirrored to
	// an asciinema v2 cast file, spooled locally while the session is
	// live and stored as recordings/<id>.cast in the object store when
	// it ends (<data_dir>/recordings on the local backend). Admins
	// turn it off and bound how long recordings are kept in Settings
	// (recordings.enabled, recordings.retention_days; #519).
	recMgr := recording.NewWithStore(db, objects, recordingsPrefix, recordingSpoolDir(cfg), true).
		WithLLM(llm.New(cfg.LLMBaseURL, cfg.LLMAPIKey, cfg.LLMModel)).
		WithPolicy(settingsReg)
	log.L.Info("terminal_recording", "enabled", recMgr.Enabled(), "retention_days", recMgr.RetentionDays(),
		"backend", objects.Backend(), "spool", recordingSpoolDir(cfg))

	// Audit-tail close for recordings: a previous instance that exited
	// without graceful shutdown leaves rows in `recording` state. Mark
	// them failed so the UI can render them as truncated rather than
	// "still recording" forever.
	// With --cluster only this replica's and dead replicas' rows: a
	// recording live on another replica is not touched (#425).
	if n, err := cl.abandonRecordings(ctx, db, "server restarted before session ended"); err != nil {
		log.L.Warn("recording_audit_close_failed", "error", err.Error())
	} else if n > 0 {
		log.L.Info("recording_audit_close", "rows", n)
	}
	if n, err := recMgr.RecoverSpool(); err != nil {
		log.L.Warn("recording_spool_recover_failed", "uploaded", n, "error", err.Error())
	} else if n > 0 {
		log.L.Info("recording_spool_recovered", "uploaded", n)
	}

	api.RegisterV1RecordingRoutes(rest, api.NewRecordingsHandler(recMgr).WithPresignedDownloads(cfg.ObjectsPresignTTL), rbac)
	api.RegisterV2FileRoutes(rest, agentLinkSvc, rbac)
	// File-transfer archive + scan + transfers REST API. The cancel
	// registry is shared between the streaming handler (which
	// registers in-flight transfers) and the cancel REST endpoint
	// (which fires the matching cancel func). The broadcaster rides
	// the existing /notify melody so frontend subscribers get progress
	// events on the same connection they already keep open for session
	// lifecycle events.
	transferCancels := api.NewTransferCancelRegistry()
	transferRecorder := api.NewDBTransferRecorder(db)
	// Fleet cards refetch (by ETag) when their project's host list
	// changes instead of polling fast (#435).
	go api.NewHostListNotifier(db, notifyHub).Run(ctx)
	previewSigner, err := cl.previewSigner()
	if err != nil {
		// crypto/rand failing at startup means the kernel CSPRNG is
		// unavailable — there's no useful degraded mode for an HTTP
		// server in that state, so fail loud.
		panic(fmt.Errorf("init preview signer: %w", err))
	}
	uploads := operations.NewFileUploads(db, agentLinkSvc, settingsReg, operations.NewTransferAudit(activityRec))
	cl.elector.Add("file-uploads", uploads.Run)
	fileTransfers := withTransferAudit(api.FileArchiveDeps{
		Service:       agentLinkSvc,
		RBAC:          rbac,
		Recorder:      transferRecorder,
		Broadcaster:   notifyHub,
		Cancels:       transferCancels,
		Uploads:       uploads,
		PreviewSigner: previewSigner,
		Drain:         cl.dr,
	}, activityRec)
	api.RegisterV2FileArchiveRoutes(rest, fileTransfers)
	api.RegisterV2TerminalRoute(rest, agentLinkSvc, rbac, recMgr, api.WithTerminalTransfers(fileTransfers))
	api.RegisterV1TunnelRoutes(rest, rbac, tunnels)
	api.RegisterV1TransferRoutes(rest, api.TransferRoutesDeps{
		DB:      db,
		RBAC:    rbac,
		Cancels: transferCancels,
		Uploads: uploads,
	})
	cl.wire(clusterHooks{
		relay: api.ClusterRelay{
			Verifier: tokenVerifier, Notify: notifyHub, Settings: settingsReg,
			Transfers: transferCancels, Runner: resumableRunner, LogLevel: logHub.SetProjectLevel, Tunnels: tunnels,
		},
		hostLogs: hostLogsH, agentLink: agentLinkH,
	})
	api.RegisterV2AgentRPCRoutes(rest, agentLinkSvc, rbac)
	registerMCP(rest, cfg, agentLinkSvc, settingsReg, rbac)
	api.RegisterV1ActivitiesRoutes(rest, activitiesH, rbac)
	api.RegisterV1CARoutes(rest, caH, rbac)
	api.RegisterV1TopologyRoutes(rest, topologyH, rbac)
	api.RegisterV1IPInfoRoutes(rest, api.NewIPInfoHandler(), rbac)
	api.RegisterV1AdminSettingsRoutes(rest, api.NewAdminSettingsHandler(settingsReg), rbac)
	api.RegisterSwaggerRoutes(rest)

	// Frontend bundle. Must be the last registration so explicit API
	// routes win first-match; webui's NoRoute handler is the catch-all
	// for both static asset serving and React Router SPA fallback.
	webui.RegisterRoutes(rest)

	// TopologyStream + observer were v1 — they relied on the
	// AgentClient map and legacy sysinfo cache. Rebuilt on top of
	// v2 in Phase IV (mesh hardening) which is the right layer for
	// topology telemetry anyway.

	// Point the info endpoint at our live agent link registry so
	// /api/v1/info's session_count reflects actual v2 connections.
	api.LiveAgentCounter = func() int { return len(agentLinkSvc.IDs()) }

	// Wire the cross-project counts of the Admin area's Server page.
	// Online threshold matches the desktop frontend's
	// lib/time.ts ONLINE_WINDOW_MS (60 s) so a host that's "green"
	// on the dashboard is also counted in live_host_count.
	const onlineWindow = 60 * time.Second
	api.Counts = func(ctx context.Context) (storage.Counts, error) {
		return db.Counts(ctx, onlineWindow)
	}

	// Sample the server process's CPU% in the background so the
	// /api/v1/info handler doesn't pay the gopsutil-blocks-1s tax
	// on every poll. Uses the same ctx as the rest of main so it
	// stops cleanly on shutdown. NewCPUSampler can technically
	// fail; we degrade by leaving api.CPUPercent at its no-op
	// default rather than aborting startup over a status-bar field.
	if cpu, err := api.NewCPUSampler(); err != nil {
		log.Warn("server.cpu_sampler_init_failed: %v", err)
	} else {
		cpu.Start(ctx)
		api.CPUPercent = cpu.Percent
	}

	// Bootstrap-secret handling. The secret is only useful while the
	// users table is empty (Bootstrap is the one-shot first-admin flow);
	// after that it's dead weight. Two failure modes the previous code
	// had:
	//   1. Logging the value at INFO meant any reader of the server log
	//      (centralised logging, journalctl, docker logs) could replay
	//      it on a re-bootstrap window.
	//   2. The value persisted in scrollback long after first admin
	//      existed, even though it had no operational use anymore.
	// Mitigation: when no admin exists, write the secret to
	// <data-dir>/bootstrap.secret with mode 0600 and log only the path.
	// When an admin exists, log a redacted marker so operators can see
	// the server is up without leaking anything.
	handleBootstrapSecret(ctx, cfg, db, auth.GetSecret())
	log.L.Info("api_ready",
		"bootstrap_secret", "<redacted; see bootstrap.secret in data dir on first run>",
		"public_base", "https://"+api.PublicAddr,
	)

	core.Ctx.RESTful = rest
	// recMgr escapes so the shutdown path can drain in-flight
	// summarisers before the process exits.
	return rest, agentLinkSvc, recMgr
}

// withTransferAudit completes the file transfer routes' wiring: every
// finished download, upload and archive writes one activity row
// through rec (operations.TransferAudit). The operation that opens a
// transfer records only refusals and failures (AuditSpec.FailuresOnly),
// leaving the outcome to this row.
func withTransferAudit(d api.FileArchiveDeps, rec *activity.Recorder) api.FileArchiveDeps {
	d.Activity = operations.NewTransferAudit(rec)
	return d
}

// tryStartServerMesh self-issues a cert-bound mesh identity for the
// server against the configured project CA and starts the mesh
// node. Any step failure is logged and returns nil — mesh is
// optional; we never abort server startup over it.
//
// issueIngressLeafFromProjectCA self-issues a server TLS leaf from
// the project CA. Agents do not need to trust it for identity (the
// link authenticates the server by its pinned Noise key); install
// scripts hand it to agents as the extra CA for the HTTPS hop. Returns
// nil, err if the project CA isn't available yet (e.g. KEK
// misconfigured) — the caller logs the error and falls back to the
// stand-alone self-signed leaf. Hosts for the SAN come from
// cfg.ExternalAddr (split off the port).
func issueIngressLeafFromProjectCA(ctx context.Context, pkiSvc *pki.Service, cfg *config.Options) (*tls.Certificate, string, string, error) {
	projectID := cfg.MeshProjectID
	if projectID == "" {
		projectID = storage.DefaultProjectID
	}
	// EnsureCA first so the private bits exist before the IssueServerCert
	// path tries to unseal them. createdBy is the seeded system user.
	if _, err := pkiSvc.EnsureCA(ctx, projectID, storage.SystemUserID); err != nil {
		return nil, "", "", fmt.Errorf("ensure project CA: %w", err)
	}
	hosts := certHostsForSAN(cfg)
	if len(hosts) == 0 {
		return nil, "", "", errors.New("--external-addr is empty")
	}
	res, err := pkiSvc.IssueServerCert(ctx, projectID, hosts, storage.SystemUserID)
	if err != nil {
		return nil, "", "", err
	}
	leaf, err := tls.X509KeyPair([]byte(res.CertPEM), []byte(res.KeyPEM))
	if err != nil {
		return nil, "", "", fmt.Errorf("parse self-issued leaf: %w", err)
	}
	return &leaf, res.CertPEM, res.KeyPEM, nil
}

// certHostsForSAN returns the SAN list the auto-issued ingress leaf
// should cover: cfg.ExternalAddr's host plus the loopback names so the
// `curl https://localhost:9443/...` bootstrap path and the `curl
// https://127.0.0.1:.../api/v1/install/...` path verify against the
// same leaf without the operator having to line up hostnames with
// public_addr. Returns an empty slice when ExternalAddr is unset.
func certHostsForSAN(cfg *config.Options) []string {
	addr := cfg.ExternalAddr
	if addr == "" {
		return nil
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr // no port — treat the whole string as the hostname
	}
	hosts := []string{host}
	for _, extra := range []string{"localhost", "127.0.0.1", "::1"} {
		if extra != host {
			hosts = append(hosts, extra)
		}
	}
	return hosts
}

// certCoversHosts returns true iff the leaf cert at certPath covers
// every host in `wants` via DNSNames or IPAddresses. Any read / parse
// failure also returns false so the caller re-issues — better to mint
// a fresh cert than to keep serving an unparseable one.
func certCoversHosts(certPath string, wants []string) bool {
	if len(wants) == 0 {
		return true
	}
	pemBytes, err := os.ReadFile(certPath)
	if err != nil {
		return false
	}
	block, _ := pem.Decode(pemBytes)
	if block == nil {
		return false
	}
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return false
	}
	have := make(map[string]struct{}, len(leaf.DNSNames)+len(leaf.IPAddresses))
	for _, d := range leaf.DNSNames {
		have[strings.ToLower(d)] = struct{}{}
	}
	for _, ip := range leaf.IPAddresses {
		have[ip.String()] = struct{}{}
	}
	for _, w := range wants {
		key := strings.ToLower(w)
		if _, ok := have[key]; ok {
			continue
		}
		// IP literals are stored canonicalised on the cert side
		// (`net.IP.String()`); compare again that way to catch
		// "::1" vs "0:0:0:0:0:0:0:1" style differences.
		if ip := net.ParseIP(w); ip != nil {
			if _, ok := have[ip.String()]; ok {
				continue
			}
		}
		return false
	}
	return true
}

// persistAutoIssuedLeaf writes the freshly-minted leaf to disk so the
// next startup reuses it, each file replaced as a whole and the key
// first. Best-effort: if the data dir is read-only we log and carry on
// with the in-memory copy. A pair that does not match, after a crash in
// between, is replaced by the next start.
func persistAutoIssuedLeaf(certPath, keyPath, certPEM, keyPEM string) {
	for _, f := range []struct {
		path, body string
		mode       os.FileMode
	}{{keyPath, keyPEM, 0o600}, {certPath, certPEM, 0o644}} { // the cert is public
		tmp := f.path + ".tmp"
		err := os.WriteFile(tmp, []byte(f.body), f.mode)
		if err == nil {
			err = os.Rename(tmp, f.path)
		}
		if err != nil {
			_ = os.Remove(tmp)
			log.L.Warn("ingress_tls_persist_failed", "path", f.path, "error", err.Error())
			return
		}
	}
	log.L.Info("ingress_tls_cert_persisted",
		"cert_path", certPath, "key_path", keyPath)
}

// logIngressCertFingerprint emits a one-line SHA-256 fingerprint of
// the active leaf so operators can cross-check it against the
// "thumbprint" their browser shows on the cert warning page.
func logIngressCertFingerprint(leaf *tls.Certificate, source string) {
	sum := sha256.Sum256(leaf.Certificate[0])
	parsed, _ := x509.ParseCertificate(leaf.Certificate[0])
	fields := []any{
		"sha256", fmt.Sprintf("%X", sum), "source", source,
	}
	if parsed != nil {
		fields = append(fields,
			"valid_from", parsed.NotBefore.UTC().Format(time.RFC3339),
			"valid_until", parsed.NotAfter.UTC().Format(time.RFC3339),
			"dns_names", parsed.DNSNames,
		)
	}
	log.L.Info("ingress_tls_cert_fingerprint", fields...)
}

// meshPeerVerifier refuses mesh peers whose certificate this server
// did not issue for projectID, or has revoked: the same check the
// agent link applies.
func meshPeerVerifier(db *storage.DB, projectID string) mesh.PeerVerifier {
	v := authn.NewAgentVerifier(authn.ProjectCA(db), db)
	return func(ctx context.Context, leaf *x509.Certificate) error {
		return v.VerifyMeshPeer(ctx, projectID, leaf)
	}
}

// issueServerMeshLeaf self-issues the server's mesh leaf for pub
// (SAN platypus://agent/server). It lasts pki.ServerCertTTL, minted
// afresh at every start and before it ends (renewMeshCert), whatever
// --agent-cert-ttl says.
func issueServerMeshLeaf(ctx context.Context, pkiSvc *pki.Service, projectID string, pub ed25519.PublicKey) (*pki.IssueResult, error) {
	return pkiSvc.IssueAgentCert(ctx, pki.IssueInput{
		ProjectID: projectID, AgentID: "server", AgentPubKey: pub, Reason: "admin", TTL: pki.ServerCertTTL,
	})
}

// startMeshIfEnabled is tryStartServerMesh when the mesh is turned on.
func startMeshIfEnabled(ctx context.Context, db *storage.DB, pkiSvc *pki.Service, cfg *config.Options, publicAddr string, settingsReg *settings.Registry) *mesh.Node {
	if !settingsReg.MeshEnabled() {
		log.L.Info("mesh_off", "hint", "turn it on in Admin, Settings, Mesh and restart the server")
		return nil
	}
	return tryStartServerMesh(ctx, db, pkiSvc, cfg, publicAddr, settingsReg)
}

// Project scoping: cfg.MeshProjectID picks which project's CA to
// chain the server's leaf to. Agents in the same project will
// trust the resulting identity via the same CA.
func tryStartServerMesh(ctx context.Context, db *storage.DB, pkiSvc *pki.Service, cfg *config.Options, publicAddr string, settingsReg *settings.Registry) *mesh.Node {
	projectID := cfg.MeshProjectID
	if projectID == "" {
		log.Error("mesh: --mesh-project is required for the server to self-issue a leaf cert; skipping")
		return nil
	}
	// Ensure (or create) the project CA, then self-issue a leaf
	// with SAN "platypus://agent/server". createdBy points at the
	// seeded system user so the project_ca.created_by_user FK resolves.
	if _, err := pkiSvc.EnsureCA(ctx, projectID, storage.SystemUserID); err != nil {
		log.Error("mesh: ensure project CA for %q: %v", projectID, err)
		return nil
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		log.Error("mesh: generate server identity key: %v", err)
		return nil
	}
	// issued_certs.issued_reason CHECK constraint (migration 000005)
	// accepts enroll | rotation | reissue | admin. "admin" is the
	// closest fit for a server-originated, non-enrollment self-issue
	// — the server is acting on its own authority to mint a mesh
	// identity. Use it rather than introducing a new enum value,
	// which would need a SQLite-flavour table-recreate migration.
	leaf, err := issueServerMeshLeaf(ctx, pkiSvc, projectID, pub)
	if err != nil {
		log.Error("mesh: self-issue server leaf: %v", err)
		return nil
	}
	certPEM, caPEM := leaf.CertPEM, leaf.CAPem
	keyDER, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		log.Error("mesh: marshal server key: %v", err)
		return nil
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
	meshID, err := mesh.LoadIdentityFromCert([]byte(certPEM), keyPEM)
	if err != nil {
		log.Error("mesh: load self identity: %v", err)
		return nil
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM([]byte(caPEM)) {
		log.Error("mesh: parse project CA PEM")
		return nil
	}

	// Bootstrap target + advertise addr both default to the server's
	// own external_addr — it's the one address every agent already
	// knows how to reach. Operators with multi-server federation needs
	// can override these via the SettingsRegistry; the YAML-side knobs
	// were deemed runtime-policy and moved out of bootstrap config.
	bootstrapTarget := publicAddr
	var advertise []string
	if publicAddr != "" {
		advertise = []string{publicAddr}
	}
	node, err := mesh.NewNode(mesh.Config{
		Identity:       meshID,
		TrustedCAs:     pool,
		ListenAddr:     "", // listener is the unified ingress
		AdvertiseAddrs: advertise,
		// Peers, DiscoveryLAN, DiscoveryInterval all flow through
		// the SettingsRegistry; cfg-side defaults are gone.
		Role:             "server",
		DiscoveryLAN:     true,
		ProjectID:        projectID,
		VerifyPeer:       meshPeerVerifier(db, projectID),
		BootstrapEnabled: bootstrapTarget != "",
		BootstrapTarget:  bootstrapTarget,
		Settings:         settingsReg,
	}, nil)
	if err != nil {
		log.Error("mesh: NewNode: %v", err)
		return nil
	}
	if err := node.Start(ctx); err != nil {
		log.Error("mesh: start: %v", err)
		return nil
	}
	go keepCert(ctx, "mesh", func(ctx context.Context) error {
		return renewMeshCert(ctx, node, time.Now(), func(ctx context.Context) (string, error) {
			leaf, err := issueServerMeshLeaf(ctx, pkiSvc, projectID, pub)
			if err != nil {
				return "", err
			}
			return leaf.CertPEM, nil
		})
	})
	log.Success("Mesh enabled: node_id=%s advertise=%v", node.NodeID(), advertise)
	return node
}

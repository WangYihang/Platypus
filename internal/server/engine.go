package server

import (
	"cmp"
	"context"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/alerts"
	"github.com/WangYihang/Platypus/internal/api"
	"github.com/WangYihang/Platypus/internal/changes"
	"github.com/WangYihang/Platypus/internal/core"
	corepluginpkg "github.com/WangYihang/Platypus/internal/core/plugin"
	"github.com/WangYihang/Platypus/internal/enrollment"
	"github.com/WangYihang/Platypus/internal/inspections"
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

// openPluginCatalog returns the marketplace catalog and the client that
// fetches what it lists. With no index they answer with empty lists, so the
// Marketplace page of a fresh deployment works.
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

// startHostPresenceNotifications wires the Feishu host online/offline
// notifier. It runs only on the elected leader so a multi-replica
// deployment sends one message per transition.
func startHostPresenceNotifications(cfg *config.Options, db *storage.DB, cl *Cluster) {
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

func NewEngine(ctx context.Context, cfg *config.Options, db *storage.DB, pkiSvc *pki.Service, settingsReg *settings.Registry, meshNode *mesh.Node, linkKeys *linkkey.Store, objects objstore.Store, cl *Cluster) (*gin.Engine, *core.AgentLinkService, *recording.Manager) {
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

	// Distributor (manifest + installer): agent binaries come from
	// <data_dir>/releases/ when an operator (or `task release:dev`)
	// populated it, else from the container image, else from the
	// binaries embedded in a "full" build,
	// else lazily from the official GitHub Release of this version.
	// See agent_releases.go.
	dist := registerDistributor(rest, cfg, settingsReg, objects)

	// Agent link service registers live v2 agents by agent_id; every
	// downstream handler that needs to reach an agent (sessionsH's
	// dispatch, terminal, file REST, RPC REST) looks it up here.
	agentLinkSvc := cl.links
	hostsH := api.NewHostsHandler(db).WithAgentLinks(agentLinkSvc).WithSettings(settingsReg).WithDistributor(dist)
	sessionsH := api.NewSessionsV2Handler(agentLinkSvc)

	enrollSvc := enrollment.New(db).WithPKI(pkiSvc).WithSettings(settingsReg)
	enrollTokensH := api.NewEnrollmentTokensHandler(db, enrollSvc)
	enrollPresetsH := api.NewEnrollmentPresetsHandler(db, dist)
	projectSecretsH := api.NewProjectSecretsHandler(db)
	accountPATH := api.NewAccountPATHandler(db, tokenVerifier)
	adminRolesH := api.NewAdminRolesHandler(db).WithRoleChangeHook(tokenVerifier.InvalidateRole)

	// /api/v1/install/<token> and /v1/manifest/* now live on the same
	// gin engine — no dedicated distributor port. distributorBase is
	// the public HTTPS origin the server is reachable at so
	// admin-minted install links copy straight into `curl -k ... | sh`.
	distributorBase := "https://" + api.PublicAddr
	allowAgentHost := agentHostAllowlist(cfg)
	installH := api.NewInstallTokensHandler(db, enrollSvc, distributorBase, dist).WithAllowedHosts(allowAgentHost)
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
	bulkTasks := cl.wireBulkTasks(api.RegisterV2BulkRPCRoutes(rest, agentLinkSvc, rbac, dist), notifyHub, objects)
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
	// on every poll. Uses the same ctx as the rest of the server so it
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

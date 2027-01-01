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
	"github.com/WangYihang/Platypus/internal/backup"
	"github.com/WangYihang/Platypus/internal/changes"
	"github.com/WangYihang/Platypus/internal/checks"
	"github.com/WangYihang/Platypus/internal/core"
	corepluginpkg "github.com/WangYihang/Platypus/internal/core/plugin"
	"github.com/WangYihang/Platypus/internal/enrollment"
	"github.com/WangYihang/Platypus/internal/inspections"
	"github.com/WangYihang/Platypus/internal/linkkey"
	"github.com/WangYihang/Platypus/internal/llm"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/logingest"
	"github.com/WangYihang/Platypus/internal/mcpserver"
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
	"github.com/WangYihang/Platypus/internal/share"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/usage"
	"github.com/WangYihang/Platypus/internal/utils/config"
	"github.com/WangYihang/Platypus/internal/webui"
	"github.com/WangYihang/Platypus/pkg/version"
)

// openPluginCatalog returns the marketplace catalog and the client that
// fetches what it lists. With no index they answer with empty lists, so the
// Marketplace page of a fresh deployment works.
func openPluginCatalog(ctx context.Context, cfg *config.Options, db *storage.DB, settingsReg *settings.Registry, indexURL string, systemBundle fs.FS) (*corepluginpkg.Catalog, *http.Client) {
	allowed, _ := notify.ParseAllowed(cfg.AllowInternalAddress) // checked by config.Options.Check
	pluginHTTP := notify.NewFetchClient(cmp.Or(indexURL, pluginindex.Address()), allowed, 90*time.Second)
	systemKey, _ := fs.ReadFile(systemBundle, "publisher.pub") // reported where it is used
	pluginCatalog := corepluginpkg.New(db.Pool, indexURL).WithHTTPClient(pluginHTTP).WithSystemKey(systemKey).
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

// newAlertChannels builds the sender of alert channels. config.Options.Check
// has checked the settings.
func newAlertChannels(cfg *config.Options, db *storage.DB, settingsReg *settings.Registry) *alerts.Channels {
	allowed, _ := notify.ParseAllowed(cfg.AllowInternalAddress)
	proxies, _ := notify.ParseProxies(cfg.AlertChannelProxy)
	channels := alerts.NewChannels(db, notify.NewWebhookClient(allowed), cfg.WebURL, log.L)
	if cfg.WebURL == cfg.DefaultWebURL() {
		channels.WebURL = func() string { return "https://" + settingsReg.Address(context.Background()) }
	}
	channels.Proxies, channels.OldBot, channels.TelegramAPI = proxies, cfg.OldBotSettings(), cfg.TelegramAPIURL
	channels.SMTP, channels.MailsPerHour = cfg.SMTP(), cfg.SMTPHourlyLimit
	channels.AlertDays, channels.DefaultZone = settingsReg.AlertRetentionDays, settingsReg.AlertTimeZone
	if len(channels.OldBot) > 0 {
		log.L.Warn("feishu_bot_removed", "ignored", channels.OldBot, "hint", "no host is reported through these settings any more; add a channel under Admin, Server channels, and remove them: docs/notifications.md")
	}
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

// registerMCP mounts /api/v1/mcp unless --mcp-enabled=false, and
// what the page that connects AI agents asks for.
func registerMCP(rest *gin.Engine, cfg *config.Options, links *core.AgentLinkService, rbac *api.RBAC) {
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
		api.RegisterMCPRoutes(rest, links, rbac, opts)
	}
}

// changesKey is the key for what is known of the inventory; without
// one no changes are recorded.
func changesKey() changes.Key {
	key, err := changes.NewKey()
	if err != nil {
		log.L.Warn("inventory_changes_off", "error", err.Error())
	}
	return key
}

func NewEngine(ctx context.Context, cfg *config.Options, db *storage.DB, pkiSvc *pki.Service, settingsReg *settings.Registry, linkKeys *linkkey.Store, objects objstore.Store, cl *Cluster, restores *backup.Incoming, status *checks.List) (*gin.Engine, *core.AgentLinkService, *recording.Manager) {
	rest := api.CreateRESTfulAPIServer()
	if err := api.SetTrustedProxies(rest, cfg.TrustedProxies); err != nil {
		log.Error("--trusted-proxy: %v", err)
		os.Exit(1)
	}

	auth := api.NewAuth()

	// The cache in front of the token lookup of every request. 30 s also limit
	// how long a revoked token works if its invalidation was missed.
	authTokenCache := optoken.NewCache(4096, 30*time.Second)
	tokenVerifier := api.NewTokenVerifier(db, authTokenCache)
	cl.sharedTickets(auth, db)
	auth.SetOpaqueVerifier(tokenVerifier)
	api.RequireSecondFactor(tokenVerifier, settingsReg)

	passkeys := passkeyPlaces(cfg, settingsReg)
	authH := api.NewAuthHandler(db, tokenVerifier, auth.GetSecret()).
		OnBootstrapped(func() { removeBootstrapSecret(cfg) }).
		WithRestores(restores).
		WithCodes(auth.Codes()).
		WithPasskeys(passkeys)
	cl.sharedLogins(authH, db)
	backups := operations.NewServerBackups(backup.NewJobs(cfg, db))
	// Every user-level revocation (admin password reset, role change,
	// user delete) clears that user's cached tokens before the
	// response goes out.
	usersH := api.NewUsersHandler(db).WithUserChangeHook(tokenVerifier.InvalidateUser).WithPasswords(authH.PasswordThrottle(), passkeys)
	// Agent log forwarding: agents' and plugins' lines land in
	// the server's own log stream and a per-host recent window; a
	// project's forwarding level is pushed to its agents on change.
	logHub := logingest.New(logingest.Options{}, nil)
	tunnels := operations.NewTunnels(db, cl.links, settingsReg)
	projectsH := api.NewProjectsHandler(db).WithLogForwardNotifier(api.RelayLogLevel(cl.bus, logHub.SetProjectLevel)).WithTunnels(tunnels)
	cl.elector.Add("member-ends", projectsH.RunMemberEnds)

	// The agent binaries and the installer; for where the binaries come from
	// see agent_releases.go.
	dist := registerDistributor(rest, cfg, settingsReg, objects)

	// Agent link service registers live v2 agents by agent_id; every
	// downstream handler that needs to reach an agent (sessionsH's
	// dispatch, terminal, file REST, RPC REST) looks it up here.
	agentLinkSvc := cl.links
	hostsH := api.NewHostsHandler(db).WithAgentLinks(agentLinkSvc).WithSettings(settingsReg).WithDistributor(dist)
	sessionsH := api.NewSessionsV2Handler(agentLinkSvc)

	enrollSvc := enrollment.New(db).WithPKI(pkiSvc).WithSettings(settingsReg).WithFirstRefusal(api.FirstRefusal())
	enrollTokensH := api.NewEnrollmentTokensHandler(db, enrollSvc)
	enrollPresetsH := api.NewEnrollmentPresetsHandler(db, dist)
	projectSecretsH := api.NewProjectSecretsHandler(db, agentLinkSvc)
	accountPATH := api.NewAccountPATHandler(db, tokenVerifier)
	accessDocumentsH := api.NewAccessDocumentsHandler(db)
	adminRolesH := api.NewAdminRolesHandler(db).WithRoleChangeHook(tokenVerifier.InvalidateRole).WithPasswords(authH.PasswordThrottle(), passkeys)

	ownHost := ownHostnames(cfg)
	allowAgentHost := agentHostAllowlist(ownHost, settingsReg.Addresses)
	installH := api.NewInstallTokensHandler(db, enrollSvc, dist).WithOwnHosts(ownHost).WithSettings(settingsReg).WithCertificateCheck(settingsReg.HasAddress)
	enrollV2H := api.NewEnrollV2Handler(enrollSvc, pkiSvc, linkKeys.Resolve).
		WithAllowedHosts(allowAgentHost).
		WithDB(db).
		WithSettings(settingsReg, ownHost).
		WithApprovalPolicy(settingsReg)

	// The system plugins of <data-dir>/system-plugins/ if it has a
	// publisher.pub, else the embedded ones. One signed with another key is
	// refused unless --system-plugins-custom-key is set.
	systemBundle, err := sysplugins.Resolve(cfg.DataDir, cfg.SystemPluginsCustomKey)
	if err != nil {
		log.Error("%v", err)
		os.Exit(1)
	}

	// The agent link resolves trust through this cache, so a project's CA
	// is parsed once per write, not once per connect.
	caPool := api.NewCAPool(db)

	// v2 agent link handler: yamux over a Noise channel inside the
	// WebSocket, the agent authenticated by its project-CA certificate
	// inside the handshake. agentLinkSvc was constructed upstream
	// because SessionsV2Handler also depends on it for
	// project-dispatch.
	agentLinkH := api.NewAgentLinkHandler(agentLinkSvc, caPool.ProjectCAFn(), linkKeys.Resolve).
		WithSettings(settingsReg).
		WithPlain(cfg.ListenPlain).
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
	rbac := api.NewRBAC(db, tokenVerifier).WithServer(settingsReg, systemBundle).WithTunnels(tunnels).WithPasskeys(passkeys)

	activityRec := activity.New(db)
	activity.SetRecorder(activityRec)
	core.SetEnrollment(enrollSvc)

	// /notify: every event is delivered only to connections allowed
	// to see it, and a socket follows its session (closed on logout
	// or revocation, current role on each event).
	notifyHub := api.NewNotifyHub(api.NotifyVisibility(db), tokenVerifier.Refresh)
	rbac.WithNotify(notifyHub)
	tokenVerifier.OnInvalidate(notifyHub.ForgetToken)
	tokenVerifier.OnInvalidateUser(notifyHub.ForgetUser)
	api.RecheckTunnels(tunnels, tokenVerifier, settingsReg)
	go notifyHub.Run(ctx)
	go db.PermissionUses().Run(ctx, func(err error) {
		if !storage.SaidOnce(err) {
			log.L.Warn("permission_uses.write_failed", "error", err.Error())
		}
	})
	go func() { // a draining server closes /notify once its grace ends (#438)
		<-cl.dr.Expired()
		notifyHub.CloseMoved()
	}()
	api.RegisterWebSocketRoutes(rest, auth, notifyHub)
	api.RegisterV1Routes(rest, auth)
	api.RegisterV1AuthRoutes(rest, authH, usersH, rbac)
	api.RegisterV1ServerBackupRoutes(rest, backups, authH.PasswordThrottle(), passkeys, rbac)
	api.RegisterV1RestoreRoutes(rest, authH)
	api.RegisterV1ProjectsRoutes(rest, projectsH, rbac)
	api.RegisterV1HostsRoutes(rest, hostsH, rbac)
	api.RegisterV1DisplayRoutes(rest, api.NewDisplayHandler(rbac), rbac)
	hostLogsH := api.NewHostLogsHandler(db, logHub)
	api.RegisterV1HostLogsRoutes(rest, hostLogsH, rbac)
	preparationH := api.NewHostPreparationHandler(agentLinkH)
	api.RegisterV1HostPreparationRoutes(rest, preparationH, rbac)
	api.RegisterV1ConfigAuditRoutes(rest, hostsH, rbac)

	// Resumable plugin jobs: the runner drives segmented plugin
	// work in the background and fires schedules; ConfigAudit results
	// and security scans are stored as such when a job completes.
	resumableInv := resumable.NewRPCInvoker(agentLinkSvc)
	resumableRunner := resumable.New(db, resumableInv, resumableInv,
		resumable.WithLogger(log.L),
		api.ResumableRelay(cl.bus),
		resumable.WithConfig(resumable.Config{DefaultPause: cfg.ResumablePause}))
	operations.StoreFinishedScans(resumableRunner, db, agentLinkSvc)
	hostsH.WithHostJobs(resumableRunner)
	// Wake an agent's waiting jobs the moment its link reconnects.
	agentLinkH.WithAgentConnectHook(resumableRunner.WakeAgent)
	// Each firing of a schedule starts its jobs through the start
	// operation as the schedule's creator, so it is authorized again:
	// a creator who lost access gets the schedule disabled.
	jobOps := operations.New(operations.Deps{DB: db, Resumable: resumableRunner})
	resumableRunner.SetScheduledStart(jobOps.ScheduledStart)
	resumableRunner.SetMayRun(jobOps.JobMayRun)
	cl.elector.Add("resumable-runner", resumableRunner.Run)
	api.RegisterV1ResumableJobRoutes(rest, api.NewResumableJobsHandler(db, resumableRunner), rbac)
	api.RegisterV1SecurityFindingsRoutes(rest, api.NewSecurityFindingsHandler(db), rbac)
	alertsChanged := api.AlertsNotifier(notifyHub)
	channels := newAlertChannels(cfg, db, settingsReg)
	channels.OnChange = alertsChanged
	cl.elector.Add("alert-channels", channels.Run)
	api.RegisterV1AlertRoutes(rest, rbac, alertsChanged, channels)
	alertEngine := alerts.NewEngine(db, log.L)
	alertEngine.OnChange = alertsChanged
	alertEngine.UsageEvery = settingsReg.MetricsInterval
	alertEngine.ItemKey = changesKey()
	cl.elector.Add("alerts", alertEngine.Run)
	inspectionsChanged := api.InspectionsNotifier(notifyHub)
	inspectionRunner := inspections.NewRunner(db, log.L)
	inspectionRunner.OnChange = inspectionsChanged
	cl.elector.Add("inspections", inspectionRunner.Run)
	api.RegisterV1InspectionRoutes(rest, rbac, inspectionsChanged)
	api.RegisterV1ProjectSessionsRoutes(rest, sessionsH, rbac)
	api.RegisterV1EnrollmentTokenRoutes(rest, enrollTokensH, rbac)
	api.RegisterV1EnrollmentPresetRoutes(rest, enrollPresetsH, rbac)
	api.RegisterV1ProjectSecretRoutes(rest, projectSecretsH, rbac)
	api.RegisterV1AccountPATRoutes(rest, accountPATH, rbac)
	api.RegisterV1AccessDocumentRoutes(rest, accessDocumentsH, rbac)
	api.RegisterV1AdminRolesRoutes(rest, adminRolesH, rbac)
	api.RegisterV1InstallTokenRoutes(rest, installH, rbac)
	api.RegisterV1SystemPluginsRoutes(rest, api.NewSystemPluginsHandler(systemBundle), rbac)
	api.RegisterV2AgentEnrollRoute(rest, enrollV2H)
	api.RegisterV2AgentLinkRoute(rest, agentLinkH)
	api.RegisterV1AgentUpgradeRoutes(rest, api.NewAgentUpgradeHandler(agentLinkSvc), rbac)
	// Bulk commands, agent upgrades and bulk plugin installs share one
	// runner.
	bulkTasks := cl.wireBulkTasks(api.RegisterV2BulkRPCRoutes(rest, agentLinkSvc, rbac, dist), notifyHub, objects)
	bulkTasks.Jobs = resumableRunner
	resumableRunner.SetOnChange(bulkTasks.JobChanged)
	hostsH.WithBulkTasks(bulkTasks)
	cl.elector.Add("scripts", api.RegisterV1ScriptRoutes(rest, agentLinkSvc, rbac, bulkTasks).RunScriptSchedules)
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

	// With the marketplace the handler can install by id and version; without
	// a catalog those installs answer 503.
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

	// Every terminal is recorded to a cast file, on local disk while it is
	// open and then in the object store. Admins turn it off and limit how long
	// recordings are kept in the settings.
	recMgr := recording.NewWithStore(db, objects, recordingsPrefix, recordingSpoolDir(cfg), true).
		WithLLM(llm.New(cfg.LLMBaseURL, cfg.LLMAPIKey, cfg.LLMModel)).
		WithPolicy(settingsReg)
	log.L.Info("terminal_recording", "enabled", recMgr.Enabled(), "retention_days", recMgr.RetentionDays(),
		"backend", objects.Backend(), "spool", recordingSpoolDir(cfg))
	projectsH.WithDeletion(agentLinkSvc, recMgr, certProject(cfg))

	// Recordings that a crashed server left open are marked failed, so that
	// the UI does not show them as running. With --cluster only those of this
	// replica and of dead ones.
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
	api.RegisterV2FileRoutes(rest, agentLinkSvc, rbac, operations.NewTransferAudit(activityRec))
	// Archives, scans and transfers. The registry connects a transfer that
	// runs with the endpoint that cancels it; progress goes out over /notify.
	transferCancels := api.NewTransferCancelRegistry()
	transferRecorder := api.NewDBTransferRecorder(db)
	// Fleet cards refetch (by ETag) when their project's host list
	// changes instead of polling fast.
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
		Direct:        operations.NewDirectFiles(db, settingsReg),
		PreviewSigner: previewSigner,
		Drain:         cl.dr,
	}, activityRec)
	api.RegisterV2FileArchiveRoutes(rest, fileTransfers)
	shared := share.NewHub()
	api.RegisterV2TerminalRoute(rest, agentLinkSvc, rbac, recMgr, shared, api.WithTerminalTransfers(fileTransfers))
	api.RegisterV1ShareRoutes(rest, rbac, shared, cl.forwarder(), fileTransfers)
	api.RegisterV1TunnelRoutes(rest, rbac, tunnels)
	api.RegisterV1DesktopRoutes(rest, rbac, operations.NewDesktops(db, agentLinkSvc, settingsReg, tunnels, recMgr), shared)
	api.RegisterV1SSHRoutes(rest, rbac, operations.NewSSHHosts(agentLinkSvc, tunnels, recMgr))
	api.RegisterV1RelayRoutes(rest, rbac, settingsReg)
	api.RegisterV1DirectPolicyRoutes(rest, rbac, settingsReg)
	api.RegisterV1JoinKeyRoutes(rest, rbac, api.JoinKeyDeps{DB: db, Enrollment: enrollSvc, Settings: settingsReg, OwnHosts: ownHost})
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
			Hosts: db.Relay(),
		},
		hostLogs: hostLogsH, preparation: preparationH, agentLink: agentLinkH,
	})
	api.RegisterV2AgentRPCRoutes(rest, agentLinkSvc, rbac)
	registerMCP(rest, cfg, agentLinkSvc, rbac)
	api.RegisterV1ActivitiesRoutes(rest, activitiesH, rbac)
	api.RegisterV1CARoutes(rest, caH, rbac)
	api.RegisterV1TopologyRoutes(rest, topologyH, rbac)
	api.RegisterV1IPInfoRoutes(rest, api.NewIPInfoHandler(), rbac)
	usageStatistics := usage.New(usage.Options{DB: db, Address: usage.Address, OffBy: cfg.UsageStatisticsOffBy(), Log: log.L})
	cl.elector.Add("usage-statistics", usageStatistics.Run)
	api.RegisterV1AdminSettingsRoutes(rest, api.NewAdminSettingsHandler(settingsReg).WithDisks(ownDisks(cfg)).WithChecks(status).
		WithKeyWithData(cfg.KEKWithData()).WithUsage(usageStatistics), rbac)
	if err := startEdition(Host{
		Context: ctx, Config: cfg, DB: db, Leader: cl.elector.Add, Checks: status,
		Routes: rest, RBAC: rbac, Operations: authH.Operations(rbac), UserChanged: tokenVerifier.InvalidateUser,
	}); err != nil {
		log.Error("%v", err)
		os.Exit(1)
	}
	api.RegisterSwaggerRoutes(rest)

	// Frontend bundle. Must be the last registration so explicit API
	// routes win first-match; webui's NoRoute handler is the catch-all
	// for both static asset serving and React Router SPA fallback.
	webui.RegisterRoutes(rest)

	// Point the info endpoint at our live agent link registry so
	// /api/v1/info's session_count reflects actual v2 connections.
	api.LiveAgentCounter = func() int { return len(agentLinkSvc.IDs()) }

	// Wire the cross-project counts of the Admin area's Server page.
	// Online threshold matches the desktop frontend's
	// lib/time.ts ONLINE_WINDOW_MS (60 s) so a host that's "green"
	// on the dashboard is also counted in live_host_count.
	api.Counts = func(ctx context.Context) (storage.Counts, error) { return db.Counts(ctx, 60*time.Second) }

	room := databaseRoom(cfg)
	api.CannotSave = func(ctx context.Context, caller *operations.Caller) *operations.CannotSave {
		return operations.CannotSaveOf(ctx, db, caller, room)
	}

	// Measure the CPU of the server in the background, as gopsutil blocks for
	// a second. If that cannot start, the info shows none.
	if cpu, err := api.NewCPUSampler(); err != nil {
		log.Warn("server.cpu_sampler_init_failed: %v", err)
	} else {
		cpu.Start(ctx)
		api.CPUPercent = cpu.Percent
	}

	// See handleBootstrapSecret: the secret is written to a file while there
	// is no admin, and never logged.
	handleBootstrapSecret(ctx, cfg, db, auth.GetSecret())
	log.L.Info("api_ready",
		"bootstrap_secret", "<redacted; see bootstrap.secret in data dir on first run>",
		"public_base", "https://"+settingsReg.Address(ctx),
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

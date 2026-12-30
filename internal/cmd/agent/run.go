package agent

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"sync/atomic"
	"time"

	"github.com/WangYihang/Platypus/internal/agent"
	"github.com/WangYihang/Platypus/internal/agent/androiddns"
	"github.com/WangYihang/Platypus/internal/agent/diskspace"
	"github.com/WangYihang/Platypus/internal/agent/drop"
	"github.com/WangYihang/Platypus/internal/agent/ending"
	"github.com/WangYihang/Platypus/internal/agent/neighbours"
	pluginrt "github.com/WangYihang/Platypus/internal/agent/plugin"
	pluginbridge "github.com/WangYihang/Platypus/internal/agent/plugin/bridge"
	"github.com/WangYihang/Platypus/internal/agent/publicip"
	"github.com/WangYihang/Platypus/internal/agent/sshserve"
	"github.com/WangYihang/Platypus/internal/agent/usage"
	"github.com/WangYihang/Platypus/internal/agent/ways"
	"github.com/WangYihang/Platypus/internal/forward"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/pkg/options"
	"github.com/WangYihang/Platypus/pkg/version"
)

// run is the agent: it returns when ctx ends or, with stopped, when the server
// stopped or removed the agent, and exits the process on what it cannot go on
// from. Its log goes to logTo.
func run(ctx context.Context, opts *options.Options, logTo io.Writer) (stopped bool) {
	if stayStopped(opts) {
		return true
	}
	end := runLinked(ctx, opts, logTo)
	if end.Begun() {
		end.Finish()
	}
	return end.Begun()
}

// runLinked is run until the agent ends.
func runLinked(ctx context.Context, opts *options.Options, logTo io.Writer) *ending.Ender {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	// The bootstrap script passes the install token via env; clear it
	// as soon as options are parsed so child processes spawned through
	// plugins cannot inherit it. The parsed opts.Token remains usable
	// for enrollment/retry.
	_ = os.Unsetenv(options.EnvInstallToken)
	_ = os.Unsetenv(options.EnvEnrollThrough)
	_ = os.Unsetenv(options.EnvJoinKey)
	hostname, _ := os.Hostname()
	logger, logShipper := setupLogging(logTo, opts.LogFormat, hostname)
	for _, name := range opts.WithoutEffect {
		logger.Warn(name + " does nothing any more and will be removed in the next release")
	}
	// One agent per data dir, before anything there is written.
	lock := lockInstance(logger, opts)
	// On Android/Termux pure-Go binaries have no /etc/resolv.conf and
	// Go's resolver falls back to localhost:53. Route lookups through
	// netd's dnsproxyd socket before any network activity (enrollment,
	// link dial, sysinfo probes).
	installAndroidDNS(logger)

	// Self-contained install bundle: when the user pasted a
	// `pinst_<base64>` token, expand it into the equivalent token,
	// server, server key and TLS CA so the rest of bootstrap stays
	// unchanged. Explicit flags still win — escape hatch for an
	// admin debugging an unrelated server.
	if err := expandInstallBundle(opts); err != nil {
		printUsage(err)
		os.Exit(1)
	}
	prepareInstallToken(logger, opts)

	identityDir := agent.ResolveIdentityDir(opts.DataDir)
	if !readyIdentity(ctx, logger, opts, identityDir) {
		return &ending.Ender{}
	}
	servers := knownServers(logger, opts, identityDir)
	// Persist (and, for a bootstrap temp binary, install a local copy
	// of) the agent before --self-delete unlinks the temp file.
	installedBin := persistRebootCommand(logger, opts)
	maybeSelfDelete(logger, opts.SelfDelete)
	if err := checkInputs(opts, identityDir, agent.HasPersistedIdentity); err != nil {
		printUsage(err)
		os.Exit(1)
	}
	warnWindowOnly(opts)

	limitHeapGrowth()

	promoteAgentID(identityDir)
	endpoint := servers.current()
	// Never the token itself: this line is forwarded to the server
	// when the project forwards info.
	logger.Info("starting agent",
		slog.String("endpoint", endpoint),
		slog.Bool("token_set", opts.Token != ""),
	)

	resolveLookOnly(logger, identityDir, opts.SelfDelete)
	keepRebootJob(logger, identityDir, "/etc/cron.d")
	// Let `look-only on|off` restart this agent in place to re-read the mark.
	installLookOnlyRestart(ctx, logger, opts, identityDir, installedBin)
	// And let a normal agent notice `look-only on` itself (within seconds) when
	// nothing restarts it from outside, e.g. a foreground agent.
	installLookOnlyWatch(ctx, logger, opts, identityDir, installedBin)

	pluginrt.SetForwarding(!opts.NoForwarding)
	pluginrt.SetDirect(!opts.NoDirect)

	// The plugin runtime is now load-bearing: every RPC handler and
	// every stream type the agent serves dispatches through a system
	// plugin. Failure to bring it up means the agent can't do
	// anything useful, so we exit hard rather than running in a
	// degraded mode that silently drops every server-initiated action.
	agentMetrics := startAgentMetrics(ctx, logger, opts.MetricsListen)
	agentMetrics.ObserveLogShipper(logShipper.Stats)
	stopTelemetry := startAgentTelemetry(ctx, logger, opts.Profiling)
	defer stopTelemetry()
	pluginRegistry, err := pluginrt.New(pluginrt.Options{
		Paths:   pluginrt.NewPaths(identityDir),
		Auditor: agentMetrics.Auditor(pluginrt.DefaultAuditor),
	})
	if err != nil {
		logger.Error("plugin registry init failed; agent cannot serve RPCs without it",
			slog.String("error", err.Error()))
		os.Exit(1)
	}
	agentMetrics.ObservePluginPools(pluginRegistry.PoolStats)
	pluginRegistry.Load(ctx)
	defer pluginRegistry.Close(ctx)
	go pluginRegistry.RunUploadCleanup(ctx)

	// No plugins are installed from here: at each connect the server pushes
	// those that are missing. Until then what needs them answers
	// plugin_not_installed.

	// Reconnect delays: exponential with full jitter, and a random
	// delay within the bound a draining server sends, so the
	// agents of a stopping replica do not stampede the others.
	reconnect := agent.NewBackoff()

	// Usage is measured across links, so a reconnect leaves no hole.
	meter := usage.New(agent.FileSystemUsage())
	disks := diskspace.New()
	go meter.Run(ctx)

	// Extra CA for the outer HTTPS hop: the one given on the command
	// line, else the one persisted at enrollment. System roots are
	// always trusted; server identity rests on the pinned link key.
	tlsCAPEM := agent.ResolveTLSCA(identityDir, opts.TLSCAPEM)

	reach := newWays(opts, identityDir, endpoint, tlsCAPEM, logger)
	reconnect.Wait = reach.Wait
	reach.OnServer(servers.hear)
	addresses := publicip.New(servers.current, reach.Direct)

	upgrades := newUpgradeRunner(logger, opts, func() string { return "https://" + servers.current() }, tlsCAPEM, installedBin, reach)
	end := newEnder(opts, identityDir, installedBin, stop)
	end.HoldUpgrades, end.DropUploads = upgrades.Hold, pluginRegistry.DropUploads
	end.FreezePlugins = pluginRegistry.Freeze
	end.Lock = lock.info()
	go watchNewServer(ctx, logger, opts, servers, upgrades.Hold, restartSelf(opts, installedBin))
	end.CloseFiles = func() { lock.close(); closeLogs(logTo) }

	var connectAttempt int
	expiry := newExpiryGuard(identityDir, logger, endpoint, lock)
	connect := func() (time.Duration, error) {
		if end.Begun() {
			<-ctx.Done()
		}
		if err := expiry.stopped(ctx); err != nil {
			return 0, agent.Permanent(err)
		}
		connectAttempt++
		endpoint = servers.use(opts)
		expiry.endpoint = endpoint
		reach.Use(endpoint)
		dialStart := time.Now()
		logger.Info("agent connect (v2)",
			slog.String("endpoint", endpoint),
			slog.Int("attempt", connectAttempt),
		)

		bootstrap := bootstrapOptions(opts, identityDir)
		bootstrap.ReenrollExpired, bootstrap.Reach = expiry.reenroll, reach
		bootstrap.OnEnrolled = func() {
			expiry.enrolled()
			reach.Enrolled()
		}
		// Only the install command starts the agent with --self-delete.
		bootstrap.ReenrollRefused = opts.SelfDelete && expiry.reenroll
		sess, err := agent.BootstrapV2(ctx, bootstrap)
		expiry.attempted(err)
		if err != nil {
			servers.failed(err)
			return 0, expiry.failed(err, connectAttempt, time.Since(dialStart))
		}
		defer sess.Close()
		rememberLinked(logger, opts, servers)
		promoteAgentID(identityDir)
		stopLogShipping := startLogShipping(ctx, sess, logShipper)
		defer stopLogShipping()
		stopCertRenewal := startCertRenewal(ctx, sess, identityDir)
		defer stopCertRenewal()
		stopUsage := startUsage(ctx, sess, meter)
		defer stopUsage()

		open := new(atomic.Int64)
		defer reach.Linked(ctx, sess, open)()

		linkStart := time.Now()
		logger.Info("v2 link established; serving streams",
			slog.String("endpoint", endpoint),
			slog.Int("attempt", connectAttempt),
			slog.Duration("dial_elapsed", time.Since(dialStart)),
		)
		// The RPC handlers call the matching system plugin through a bridge.
		// The stream types that plugins claim in their manifests go through
		// pluginRegistry.DispatchStream; only FILE_UPLOAD is served by Go code
		// (internal/agent/plugin/upload.go).
		serveErr := agent.ServeLink(ctx, sess, agent.AgentHandlerDeps{
			RPC: agent.AgentRPCHandlers{
				Exec:               pluginbridge.Exec(pluginRegistry),
				ListDir:            pluginbridge.ListDir(pluginRegistry),
				Stat:               pluginbridge.Stat(pluginRegistry),
				Delete:             pluginbridge.Delete(pluginRegistry),
				Rename:             pluginbridge.Rename(pluginRegistry),
				Mkdir:              pluginbridge.Mkdir(pluginRegistry),
				Chmod:              pluginbridge.Chmod(pluginRegistry),
				SysInfo:            agent.SysInfoOfHost(addresses.Find, pluginbridge.SysInfo(pluginRegistry)),
				ProcessList:        pluginbridge.ProcessList(pluginRegistry),
				SecurityScan:       pluginbridge.SecurityScan(pluginRegistry),
				ListSecurityChecks: pluginbridge.ListSecurityChecks(pluginRegistry),
				ConfigAudit:        pluginbridge.ConfigAudit(pluginRegistry),
				ListConfigAuditors: pluginbridge.ListConfigAuditors(pluginRegistry),
				Neighbours:         neighbours.Handle,
				ConnectCheck:       forward.NewConnector().Check,
				PluginCall:         pluginRegistry.Invoke,
			},
			Upgrade:           upgradeHandler(upgrades),
			PluginMgmt:        pluginRegistry.HandleMgmt,
			PluginStream:      pluginRegistry.DispatchStream,
			TCPConnect:        forwarding(opts),
			Direct:            directServer(opts, endpoint),
			SSH:               sshserve.Host{Data: identityDir, NoForwarding: opts.NoForwarding}.Serve,
			Terminals:         pluginRegistry.HasTerminals,
			DiskSpace:         disks.Handle,
			DropPlace:         drop.Finder{InFront: pluginrt.InFront}.Handle,
			End:               end.Handle,
			OnRelayHosts:      reach.Take,
			OnServerAddresses: servers.told,
			Open:              open,
			OnDrain: func(within time.Duration, reason string) {
				logger.Info("server is draining; reconnecting after a random delay",
					slog.String("reason", reason), slog.Duration("within", within))
				reconnect.Drained(within)
			},
		})
		reason := "peer_close"
		if serveErr != nil {
			reason = serveErr.Error()
		}
		logger.Info("v2 link terminated",
			slog.String("endpoint", endpoint),
			slog.Int("attempt", connectAttempt),
			slog.Duration("link_duration", time.Since(linkStart)),
			slog.String("reason", reason),
		)
		return time.Since(linkStart), serveErr
	}

	notify := func(err error, next time.Duration) {
		// One line per failure with the error and the delay: otherwise the
		// operator sees only repeated attempts to connect.
		logger.Warn("agent connect failed, retrying",
			slog.String("error", err.Error()),
			slog.Duration("next_retry_in", next),
			slog.Int("attempt", connectAttempt),
		)
	}
	if err := agent.ReconnectLoop(ctx, reconnect, connect, notify); err != nil {
		logger.Error("connection loop terminated", slog.String("error", err.Error()))
		os.Exit(1)
	}
	logger.Info("agent stopped")
	return end
}

// newWays is how the agent of opts reaches its server. It exits the process on
// an --enroll-through that is none.
func newWays(opts *options.Options, identityDir, endpoint string, tlsCAPEM []byte, logger *slog.Logger) *ways.Ways {
	reach, err := ways.New(ways.Options{
		Root: identityDir, Server: endpoint, TLSCAPEM: tlsCAPEM, Port: ways.Port, Log: logger, Through: opts.EnrollThrough, NoCarry: opts.NoRelay,
	})
	if err != nil {
		printUsage(fmt.Errorf("--enroll-through: %w", err))
		os.Exit(1)
	}
	return reach
}

// bootstrapOptions is what enrolls and links the agent of opts.
func bootstrapOptions(opts *options.Options, identityDir string) agent.BootstrapV2Options {
	endpoint := fmt.Sprintf("%s:%d", opts.RemoteHost, opts.RemotePort)
	hostname, _ := os.Hostname()
	return agent.BootstrapV2Options{
		IdentityDir:     identityDir,
		ServerURL:       fmt.Sprintf("wss://%s/api/v1/agent/link", endpoint),
		EnrollURL:       fmt.Sprintf("https://%s", endpoint),
		PAT:             opts.Token,
		ServerKey:       opts.ServerKey,
		TLSCAPEM:        opts.TLSCAPEM,
		Hostname:        hostname,
		BuildVersion:    version.Version,
		BuildCommit:     version.Commit,
		BuildDate:       version.Date,
		ProtocolVersion: link.ProtocolVersion,
		AgentSupport:    pluginrt.AdvertisementProto(),
	}
}

func installAndroidDNS(logger *slog.Logger) {
	if androiddns.Install() {
		logger.Info("android DNS resolver installed via dnsproxyd")
	}
}

// forwarding returns the handler of port forwarding for a new link. With --no-forwarding
// there is none.
func forwarding(opts *options.Options) func(context.Context, io.ReadWriteCloser, []byte) error {
	if opts.NoForwarding {
		return nil
	}
	return forward.NewConnector().Serve
}

// directServer is the server, for connections that do not go through it, or
// empty with --no-direct.
func directServer(opts *options.Options, endpoint string) string {
	if opts.NoDirect {
		return ""
	}
	return endpoint
}

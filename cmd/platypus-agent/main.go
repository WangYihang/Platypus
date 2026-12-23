package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/WangYihang/Platypus/internal/agent"
	"github.com/WangYihang/Platypus/internal/agent/androiddns"
	"github.com/WangYihang/Platypus/internal/agent/diskspace"
	"github.com/WangYihang/Platypus/internal/agent/neighbours"
	pluginrt "github.com/WangYihang/Platypus/internal/agent/plugin"
	pluginbridge "github.com/WangYihang/Platypus/internal/agent/plugin/bridge"
	"github.com/WangYihang/Platypus/internal/agent/usage"
	"github.com/WangYihang/Platypus/internal/forward"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/mesh"
	"github.com/WangYihang/Platypus/pkg/installbundle"
	"github.com/WangYihang/Platypus/pkg/options"
	"github.com/WangYihang/Platypus/pkg/version"
)

func main() {
	opts, err := options.InitOptions()
	if err != nil {
		printUsage(err)
		os.Exit(1)
	}
	if opts.Service != "" {
		if err := manageService(opts); err != nil {
			fmt.Fprintln(os.Stderr, "platypus-agent: "+err.Error())
			os.Exit(1)
		}
		return
	}
	// Re-exec into the background before clearing the token env so the
	// detached child inherits the bootstrap environment it needs.
	if maybeDetach(opts) || runAsService(opts) {
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	run(ctx, opts, os.Stderr)
}

// run is the agent: it returns when ctx ends, and exits the process on what
// it cannot go on from. Its log goes to logTo.
func run(ctx context.Context, opts *options.Options, logTo io.Writer) {
	// The bootstrap script passes the install token via env; clear it
	// as soon as options are parsed so child processes spawned through
	// plugins cannot inherit it. The parsed opts.Token remains usable
	// for enrollment/retry.
	_ = os.Unsetenv(options.EnvInstallToken)
	hostname, _ := os.Hostname()
	logger, logShipper := setupLogging(logTo, opts.LogFormat, hostname)
	// One agent per data dir, before anything there is written.
	lock := lockInstance(logger, opts)
	// Persist (and, for a bootstrap temp binary, install a local copy
	// of) the agent before --self-delete unlinks the temp file.
	installedBin := persistRebootCommand(logger, opts)
	maybeSelfDelete(logger, opts.SelfDelete)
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

	recallServer(opts, identityDir)
	if err := checkInputs(opts, identityDir, agent.HasPersistedIdentity); err != nil {
		printUsage(err)
		os.Exit(1)
	}

	limitHeapGrowth()
	state := agent.Init()
	meshPeers := append([]string(nil), opts.MeshPeers...)

	// Mesh state lives under the active enrollment's per-CA subdir.
	// Migrate any pre-multi-CA flat layout so the active pointer
	// becomes meaningful before we read it.
	if err := agent.MigrateLegacyIdentity(identityDir); err != nil {
		logger.Warn("migrate legacy identity", slog.String("error", err.Error()))
	}
	promoteAgentID(identityDir)
	endpoint := fmt.Sprintf("%s:%d", opts.RemoteHost, opts.RemotePort)
	// Never the token itself: this line is forwarded to the server
	// when the project forwards info.
	logger.Info("starting agent",
		slog.String("endpoint", endpoint),
		slog.Bool("token_set", opts.Token != ""),
	)

	// Agents do not join the mesh yet: see tryStartMesh.
	if node := tryStartMesh(ctx, logger, identityDir, meshPeers, opts); node != nil {
		agent.AttachMesh(state, node)
	}

	pluginrt.SetForwarding(!opts.NoForwarding)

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

	// No local system-plugin bootstrap. The server is the single
	// source of truth: on every successful agent_link connect it
	// reconciles the catalog by pushing any missing plugins from
	// its data-dir bundle. Until the first reconcile finishes,
	// RPCs that need plugins return plugin_not_installed and the
	// UI shows a friendly install prompt.

	// Reconnect delays: exponential with full jitter, and a random
	// delay within the bound a draining server sends (#438), so the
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

	var connectAttempt int
	expiry := newExpiryGuard(identityDir, logger, endpoint, lock)
	connect := func() (time.Duration, error) {
		if err := expiry.stopped(ctx); err != nil {
			return 0, agent.Permanent(err)
		}
		connectAttempt++
		dialStart := time.Now()
		logger.Info("agent connect (v2)",
			slog.String("endpoint", endpoint),
			slog.Int("attempt", connectAttempt),
		)

		bootstrap := bootstrapOptions(opts, identityDir)
		bootstrap.ReenrollExpired, bootstrap.OnEnrolled = expiry.reenroll, expiry.enrolled
		sess, err := agent.BootstrapV2(ctx, bootstrap)
		expiry.attempted(err)
		if err != nil {
			return 0, expiry.failed(err, connectAttempt, time.Since(dialStart))
		}
		defer sess.Close()
		rememberServer(logger, opts, identityDir)
		promoteAgentID(identityDir)
		stopLogShipping := startLogShipping(ctx, sess, logShipper)
		defer stopLogShipping()
		stopCertRenewal := startCertRenewal(ctx, sess, identityDir)
		defer stopCertRenewal()
		stopUsage := startUsage(ctx, sess, meter)
		defer stopUsage()

		linkStart := time.Now()
		logger.Info("v2 link established; serving streams",
			slog.String("endpoint", endpoint),
			slog.Int("attempt", connectAttempt),
			slog.Duration("dial_elapsed", time.Since(dialStart)),
		)
		// Every RPC handler dispatches through a bridge wrapper that
		// proxies to the matching system plugin. Stream-type
		// dispatch goes through pluginRegistry.DispatchStream below
		// — the wasm system plugins (sys-files-read [file_read +
		// file_scan + file_archive], sys-files-write [file_write],
		// sys-process [process_open], sys-tunnel-pull) claim the
		// corresponding STREAM_TYPE_* and
		// serve every wire frame in-sandbox. The one Go-resident file
		// stream is FILE_UPLOAD (internal/agent/plugin/upload.go).
		serveErr := agent.ServeLink(ctx, sess, agent.AgentHandlerDeps{
			RPC: agent.AgentRPCHandlers{
				Exec:               pluginbridge.Exec(pluginRegistry),
				ListDir:            pluginbridge.ListDir(pluginRegistry),
				Stat:               pluginbridge.Stat(pluginRegistry),
				Delete:             pluginbridge.Delete(pluginRegistry),
				Rename:             pluginbridge.Rename(pluginRegistry),
				Mkdir:              pluginbridge.Mkdir(pluginRegistry),
				Chmod:              pluginbridge.Chmod(pluginRegistry),
				SysInfo:            agent.SysInfoOfHost(pluginbridge.SysInfo(pluginRegistry)),
				ProcessList:        pluginbridge.ProcessList(pluginRegistry),
				SecurityScan:       pluginbridge.SecurityScan(pluginRegistry),
				ListSecurityChecks: pluginbridge.ListSecurityChecks(pluginRegistry),
				ConfigAudit:        pluginbridge.ConfigAudit(pluginRegistry),
				ListConfigAuditors: pluginbridge.ListConfigAuditors(pluginRegistry),
				Neighbours:         neighbours.Handle,
				ConnectCheck:       forward.NewConnector().Check,
				PluginCall:         pluginRegistry.Invoke,
			},
			Upgrade:      buildUpgradeHandler(logger, opts, fmt.Sprintf("https://%s", endpoint), tlsCAPEM, installedBin),
			PluginMgmt:   pluginRegistry.HandleMgmt,
			PluginStream: pluginRegistry.DispatchStream,
			TCPConnect:   forwarding(opts),
			DiskSpace:    disks.Handle,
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
		// Without this, every connect/enroll failure gets swallowed
		// by backoff and the operator sees nothing but repeating
		// "agent connect (v2)" lines — the exact reason several
		// recent debugging sessions had to resort to server-side
		// packet captures. Log one line per failure with the actual
		// error string and the retry delay.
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
	_ = state // kept for when mesh Phase IV wires v2 back into agent.State
	logger.Info("agent stopped")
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

// startCertRenewal renews the agent's certificate over link while it
// is up (agent.CertRenewer); call the returned func when the link ends.
func startCertRenewal(ctx context.Context, sess agent.LinkOpener, identityDir string) func() {
	r := &agent.CertRenewer{Root: identityDir}
	return whileLinked(ctx, "certificate renewal", func(ctx context.Context) error { return r.Serve(ctx, sess) })
}

// startUsage sends what meter measures over link until the returned
// func is called.
func startUsage(ctx context.Context, sess usage.Opener, meter *usage.Meter) func() {
	return whileLinked(ctx, "usage reporting", func(ctx context.Context) error { return meter.Serve(ctx, sess) })
}

// whileLinked runs serve in the background; the returned func ends it and
// waits for it.
func whileLinked(ctx context.Context, what string, serve func(ctx context.Context) error) func() {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := serve(ctx); err != nil {
			log.L.Debug(what+" stopped on this link", slog.String("error", err.Error()))
		}
	}()
	return func() {
		cancel()
		<-done
	}
}

// expiryGuard handles an agent whose own certificate has expired. It
// cannot renew itself, but re-running the install command recovers it:
// that process enrolls again with its token (on its first connect
// only, or while that enrollment fails to reach the server). An agent
// process without that chance stays (and its @reboot job with it) and
// looks again every hour, until another agent process re-enrolls the
// host: the identity on disk then has a new key and this process stops
// instead of competing for the new identity's link. It gives the
// instance lock up while it waits, so that the other process can start.
type expiryGuard struct {
	root     string
	logger   *slog.Logger
	endpoint string
	// key is the key of the identity last found expired, nil once
	// this process linked or wrote an identity itself.
	key []byte
	// reenroll lets the next connect enroll an expired identity again
	// with the install token (BootstrapV2Options.ReenrollExpired).
	reenroll bool
	lock     *instanceLock
}

func newExpiryGuard(root string, logger *slog.Logger, endpoint string, lock *instanceLock) *expiryGuard {
	return &expiryGuard{root: root, logger: logger, endpoint: endpoint, reenroll: true, lock: lock}
}

// stopped returns why the connect loop must stop before dialing: ctx
// ended, or another process replaced the expired identity or is about to.
func (g *expiryGuard) stopped(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if g.key != nil && !activeKeyIs(g.root, g.key) {
		g.logger.Info("this host was enrolled again by another agent process; this one stops")
		return errors.New("agent: identity replaced by a re-enrollment")
	}
	// Held already, unless this process waited with an expired identity.
	return g.lock.acquire(0)
}

// enrolled records that this process wrote a fresh identity: a key
// change on disk is then its own (BootstrapV2Options.OnEnrolled).
func (g *expiryGuard) enrolled() { g.key = nil }

// attempted records the outcome of a connect (nil: linked). Only the
// first connect re-enrolls an expired identity, and the next ones for
// as long as that enrollment cannot reach the server.
func (g *expiryGuard) attempted(err error) {
	if err == nil {
		g.key = nil
	}
	g.reenroll = g.reenroll && reenrollUnreached(err)
}

// reenrollUnreached reports whether err is a re-enrollment of an
// expired identity that failed in transport, before the server
// answered.
func reenrollUnreached(err error) bool {
	var ne net.Error
	return errors.Is(err, agent.ErrCertificateExpired) && errors.As(err, &ne)
}

// failed logs why a connect failed and returns the error for the reconnect
// loop: with err as it is, that tries again.
func (g *expiryGuard) failed(err error, attempt int, elapsed time.Duration) error {
	// Approval gate: the agent is enrolled but the operator hasn't clicked
	// Approve yet. Don't spam the log with the full error chain: print a
	// single friendly status line and let the backoff retry.
	if errors.Is(err, link.ErrPendingApproval) {
		g.logger.Info("agent waiting for admin approval — ask an administrator to approve this host in the Web UI",
			slog.String("endpoint", g.endpoint),
			slog.Int("attempt", attempt),
		)
		return err
	}
	// Hard reject: the cert is dead from the server's perspective
	// (rejected, revoked, wrong project) or the agent has no server key to
	// authenticate the server. Stop retrying, unless the agent's own
	// certificate expired (see refused).
	if errors.Is(err, link.ErrApprovalRejected) || errors.Is(err, link.ErrLinkDenied) ||
		errors.Is(err, agent.ErrNoServerKey) || errors.Is(err, agent.ErrCertificateExpired) {
		return g.refused(err)
	}
	g.logger.Warn("agent bootstrap failed",
		slog.String("endpoint", g.endpoint),
		slog.Int("attempt", attempt),
		slog.Duration("elapsed", elapsed),
		slog.String("error", err.Error()),
	)
	return err
}

// refused handles a hard refusal: when the agent's own certificate has
// expired, a retry with the usual backoff while re-enrolling it has
// not reached the server, else an hourly retry; otherwise a permanent
// stop.
func (g *expiryGuard) refused(err error) error {
	if notAfter, expired := agent.IdentityExpired(g.root, time.Now()); expired &&
		(errors.Is(err, link.ErrLinkDenied) || errors.Is(err, agent.ErrCertificateExpired)) {
		g.key = activeKey(g.root)
		if g.reenroll {
			g.logger.Warn("agent certificate expired; re-enrolling with the install token could not reach the server, retrying",
				slog.String("endpoint", g.endpoint),
				slog.String("error", err.Error()),
			)
			return err
		}
		g.logger.Error("agent "+agent.ExpiredCertificateHelp(notAfter),
			slog.String("endpoint", g.endpoint),
			slog.String("error", err.Error()),
		)
		g.lock.release()
		return agent.RetryAfter(err, time.Hour)
	}
	g.logger.Error("agent cannot link to the server; obtain a fresh install command and re-enroll",
		slog.String("endpoint", g.endpoint),
		slog.String("error", err.Error()),
	)
	return agent.Permanent(err)
}

// activeKey is the public key of the active identity under root, nil
// when there is none.
func activeKey(root string) []byte {
	id, err := agent.LoadActiveIdentity(root)
	if err != nil {
		return nil
	}
	return id.PrivateKey.Public().(ed25519.PublicKey)
}

// activeKeyIs reports whether the active identity under root still has
// key. An identity that cannot be read counts as unchanged.
func activeKeyIs(root string, key []byte) bool {
	cur := activeKey(root)
	return cur == nil || bytes.Equal(cur, key)
}

// enrolledCert is the certificate of the active identity under identityDir,
// nil when there is none.
func enrolledCert(identityDir string) *x509.Certificate {
	id, err := agent.LoadActiveIdentity(identityDir)
	if err != nil {
		return nil
	}
	block, _ := pem.Decode(id.CertPEM)
	if block == nil {
		return nil
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil
	}
	return cert
}

// promoteAgentID puts the ID of the enrolled agent into every log line; a
// fresh install has none until its first link.
func promoteAgentID(identityDir string) {
	if cert := enrolledCert(identityDir); cert != nil {
		if agentID := agentIDFromURIs(cert.URIs); agentID != "" {
			logAgentID.Store(&agentID)
		}
	}
}

// tryStartMesh loads the enrolled cert material, builds a cert-
// bound mesh.Identity + project-CA pool, and starts mesh. Any
// step failing is logged and returns nil — the agent continues in
// pure hub-and-spoke mode.
//
// Agents do not join the mesh yet (docs/agent-link.md, "The mesh"): this
// looks in identityDir itself, where MigrateLegacyIdentity leaves no
// identity, and so ends at ErrIdentityNotFound. With LoadActiveIdentity
// every enrolled agent would join, and look for others in its local network
// unless --no-mesh-discovery is given.
func tryStartMesh(ctx context.Context, logger *slog.Logger, identityDir string, peers []string, opts *options.Options) *mesh.Node {
	agentID, err := agent.LoadIdentity(identityDir)
	if err != nil {
		if errors.Is(err, agent.ErrIdentityNotFound) {
			logger.Debug("mesh: agents do not join yet")
		} else {
			logger.Error("mesh: load agent identity", slog.String("error", err.Error()))
		}
		return nil
	}
	meshID, err := meshIdentityFromAgentID(agentID)
	if err != nil {
		logger.Error("mesh: build cert-bound identity", slog.String("error", err.Error()))
		return nil
	}
	pool, err := certPoolFromPEM(agentID.CAPEM)
	if err != nil {
		logger.Error("mesh: parse project CA", slog.String("error", err.Error()))
		return nil
	}
	projectID := ""
	if cert := enrolledCert(identityDir); cert != nil {
		projectID = projectIDFromURIs(cert.URIs)
	}
	node, err := mesh.NewNode(mesh.Config{
		Identity:          meshID,
		TrustedCAs:        pool,
		ListenAddr:        opts.MeshListen,
		Peers:             peers,
		AdvertiseAddrs:    opts.MeshAdvertise,
		Role:              "agent",
		DiscoveryLAN:      opts.MeshDiscoveryLAN,
		DiscoveryInterval: opts.MeshDiscoveryInterval,
		ProjectID:         projectID,
	}, logger)
	if err != nil {
		logger.Error("mesh init", slog.String("error", err.Error()))
		return nil
	}
	if err := node.Start(ctx); err != nil {
		logger.Error("mesh start", slog.String("error", err.Error()))
		return nil
	}

	if opts.MeshListen != "" {
		handler := mesh.NewLinkHandler(node, func() *x509.CertPool { return pool })
		pl, err := mesh.NewPeerListener(opts.MeshListen, meshID, pool, handler)
		if err != nil {
			logger.Error("mesh peer listener init", slog.String("error", err.Error()))
			return node
		}
		go func() {
			if err := pl.Serve(); err != nil {
				logger.Error("mesh peer listener serve", slog.String("error", err.Error()))
			}
		}()
		go func() {
			<-ctx.Done()
			shutdownCtx, cancel := contextWithTimeout(2 * time.Second)
			defer cancel()
			_ = pl.Shutdown(shutdownCtx)
		}()
		logger.Info("mesh peer listener up", slog.String("addr", pl.Addr()))
	}

	logger.Info("mesh enabled",
		slog.String("node_id", node.NodeID()),
		slog.String("listen", node.ListenerAddr()))
	return node
}

// checkInputs enforces that the agent knows a server and, until it is
// enrolled, has an install token.
func checkInputs(opts *options.Options, identityDir string, enrolled func(string) bool) error {
	if opts.Token == "" && !enrolled(identityDir) {
		return options.ErrMissingToken
	}
	if opts.RemoteHost == "" || opts.RemotePort == 0 {
		return options.ErrMissingServer
	}
	return nil
}

func installAndroidDNS(logger *slog.Logger) {
	if androiddns.Install() {
		logger.Info("android DNS resolver installed via dnsproxyd")
	}
}

func contextWithTimeout(d time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), d)
}

// meshIdentityFromAgentID turns the enrolled agent.Identity (cert
// PEM + parsed Ed25519 key) into a mesh.Identity by re-marshalling
// the key to PKCS#8 PEM and feeding both into LoadIdentityFromCert.
func meshIdentityFromAgentID(id *agent.Identity) (*mesh.Identity, error) {
	keyDER, err := x509.MarshalPKCS8PrivateKey(id.PrivateKey)
	if err != nil {
		return nil, fmt.Errorf("marshal agent key: %w", err)
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
	return mesh.LoadIdentityFromCert(id.CertPEM, keyPEM)
}

// certPoolFromPEM builds an x509.CertPool from one or more
// concatenated CERTIFICATE PEM blocks.
func certPoolFromPEM(caPEM []byte) (*x509.CertPool, error) {
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caPEM) {
		return nil, errors.New("no valid CERTIFICATE blocks in CA PEM")
	}
	return pool, nil
}

// buildUpgradeHandler wires an UpgradeRunner against this binary's
// resolved path, the outer-TLS trust (system roots + optional extra
// CA), and the baked-in signing
// pubkey. Returns a UpgradeHandler closure suitable for
// AgentHandlerDeps.Upgrade.
//
// The returned handler is nil — and therefore answers
// STREAM_TYPE_AGENT_UPGRADE with StreamReject{"unsupported_type"} —
// only when self-upgrade can't run safely on this binary: empty
// pubkey (release pipeline didn't sign), or os.Executable failed.
// Both cases are logged once at startup so operators see the
// degraded mode without trawling the wire.
func buildUpgradeHandler(logger *slog.Logger, opts *options.Options, distributorBaseURL string, tlsCAPEM []byte, installedBin string) agent.UpgradeHandler {
	if agent.SigningPublicKey == "" {
		logger.Warn("self-upgrade disabled: AGENT_SIGNING_PUBKEY not baked into this build (build with -ldflags '-X github.com/WangYihang/Platypus/internal/agent.SigningPublicKey=<base64-pubkey>')")
		return nil
	}
	// A bootstrap-started agent runs from a temp file it deleted;
	// upgrades replace its installed copy, the one the reboot command
	// runs.
	binPath := installedBin
	if binPath == "" {
		var err error
		binPath, err = agent.ResolveBinaryPath()
		if err != nil || binPath == "" {
			logger.Warn("self-upgrade disabled: cannot resolve own binary path",
				slog.String("error", fmt.Sprintf("%v", err)))
			return nil
		}
	}
	runner := &agent.UpgradeRunner{
		DistributorBaseURL:  distributorBaseURL,
		HTTPClient:          newDistributorHTTPClient(logger, tlsCAPEM),
		SigningPublicKeyB64: agent.SigningPublicKey,
		BinaryPath:          binPath,
		Restart:             restartFn(opts, binPath),
		CurrentVersion:      version.Version,
	}
	return runner.Handle
}

// newDistributorHTTPClient uses ordinary HTTPS trust — system roots
// plus the optional extra CA — like the rest of the agent's outer
// hop. Authenticity of what it downloads rests on the manifest and
// artifact signatures (SigningPublicKey), not on the TLS peer, so the
// download works through any TLS-terminating proxy. Generous timeout
// because artifact downloads can run minutes on slow links. Reused
// across all phases of one upgrade so the manifest, signature, and
// artifact GETs share a single TLS handshake.
func newDistributorHTTPClient(logger *slog.Logger, tlsCAPEM []byte) *http.Client {
	tlsCfg, err := agent.OuterTLSConfig(tlsCAPEM)
	if err != nil {
		logger.Warn("self-upgrade: ignoring unusable extra TLS CA; using system roots",
			slog.String("error", err.Error()))
		tlsCfg, _ = agent.OuterTLSConfig(nil)
	}
	return &http.Client{
		Timeout: 30 * time.Minute, // as long as the server gives a slow link
		Transport: &http.Transport{
			Proxy:           http.ProxyFromEnvironment,
			TLSClientConfig: tlsCfg,
		},
	}
}

// agentIDFromURIs extracts the agent_id encoded in the cert's
// "platypus://agent/<id>" URI SAN. Mirrors the server-side
// parseAgentSANs but trimmed to the single field the agent-side log
// base needs. Returns "" when no matching SAN is present (older
// fixtures, malformed certs).
func agentIDFromURIs(uris []*url.URL) string {
	for _, u := range uris {
		if u == nil || u.Scheme != "platypus" || u.Host != "agent" {
			continue
		}
		return strings.TrimPrefix(u.Path, "/")
	}
	return ""
}

// projectIDFromURIs is the project_id companion to agentIDFromURIs.
// Lets the agent side derive the project from the enrolled cert
// without an extra config flag — the same data the server side
// already checks when it verifies the cert carried in the link
// handshake.
func projectIDFromURIs(uris []*url.URL) string {
	for _, u := range uris {
		if u == nil || u.Scheme != "platypus" || u.Host != "project" {
			continue
		}
		return strings.TrimPrefix(u.Path, "/")
	}
	return ""
}

// expandInstallBundle inspects opts.Token for the `pinst_` prefix
// and, when present, replaces opts.Token with the bundle's PAT and
// fills opts.RemoteHost / RemotePort, opts.ServerKey and opts.TLSCAPEM
// from the bundle where the operator didn't set them explicitly.
//
// No-op (nil error) when no bundle was supplied.
func expandInstallBundle(opts *options.Options) error {
	if !installbundle.Looks(opts.Token) {
		return nil
	}
	b, err := installbundle.Decode(opts.Token)
	if err != nil {
		return fmt.Errorf("install bundle: %w", err)
	}
	opts.Token = b.PAT
	if opts.RemoteHost == "" || opts.RemotePort == 0 {
		// Bundle's server endpoint fills in only when the operator
		// didn't override on the CLI / env var.
		host, port, err := splitBundleHostPort(b.Server)
		if err != nil {
			return fmt.Errorf("install bundle: %w", err)
		}
		opts.RemoteHost = host
		opts.RemotePort = port
	}
	if opts.ServerKey == "" {
		opts.ServerKey = b.ServerKey
	}
	if len(opts.TLSCAPEM) == 0 && b.TLSCAPEM != "" {
		opts.TLSCAPEM = []byte(b.TLSCAPEM)
	}
	return nil
}

// splitBundleHostPort splits a "host:port" string. Mirrors the
// pkg/options helper but kept local here so the agent main.go has
// no cross-package dep just for one trivial parse.
func splitBundleHostPort(s string) (string, int, error) {
	i := strings.LastIndex(s, ":")
	if i <= 0 || i == len(s)-1 {
		return "", 0, fmt.Errorf("expected host:port, got %q", s)
	}
	host := s[:i]
	port, err := strconv.Atoi(s[i+1:])
	if err != nil {
		return "", 0, fmt.Errorf("port: %w", err)
	}
	return host, port, nil
}

// printUsage writes a short hint to stderr when bootstrap inputs
// (token / server address) are missing in a state that can't
// recover from persisted identity. kong already produces a full
// flags listing on --help; this is just the "you ran the binary
// with no args and have no enrolled state on disk" guidance.
func printUsage(err error) {
	fmt.Fprintln(os.Stderr, "platypus-agent — connect a host to a Platypus server")
	fmt.Fprintln(os.Stderr)
	fmt.Fprintln(os.Stderr, "First-run bootstrap needs an install token, the server address and the")
	fmt.Fprintln(os.Stderr, "server's link key (all three are in the install command from the Web UI).")
	fmt.Fprintln(os.Stderr, "Pass them as: platypus-agent --server HOST:PORT --server-key KEY <install-token>")
	fmt.Fprintln(os.Stderr, "Or as a single install bundle: platypus-agent pinst_...")
	fmt.Fprintln(os.Stderr, "Or as a single token from the Web UI: platypus-agent <HOST:PORT@token>")
	fmt.Fprintln(os.Stderr, "Or via env: "+options.EnvServerAddr+" + "+options.EnvInstallToken)
	fmt.Fprintln(os.Stderr)
	fmt.Fprintln(os.Stderr, "After enrollment, persisted identity under --data-dir lets re-runs need")
	fmt.Fprintln(os.Stderr, "neither value. Run with --help for the full flag listing.")
	if err != nil {
		fmt.Fprintln(os.Stderr)
		fmt.Fprintln(os.Stderr, "Error:", err.Error())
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

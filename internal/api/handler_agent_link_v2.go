package api

import (
	"context"
	"crypto/ed25519"
	"crypto/subtle"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/logfwd"
	"github.com/WangYihang/Platypus/internal/logingest"
	"github.com/WangYihang/Platypus/internal/metrics"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// CertPoolFunc returns the live project-CA pool. Passing a function
// rather than a *x509.CertPool lets the server swap pools at runtime
// when operators rotate a project CA without restarting the process.
// The mesh link handler still uses it; the agent link verifies
// against the agent's own project CA (ProjectCAFunc).
type CertPoolFunc func() *x509.CertPool

// ProjectCAFunc returns the trust pool holding exactly one project's
// CA, or storage.ErrNotFound when the project has none.
type ProjectCAFunc func(ctx context.Context, projectID string) (*x509.CertPool, error)

// AgentLinkHandler serves the v2 agent link endpoint. Agents dial
// here over WebSocket — through any number of TLS-terminating
// proxies — and run a Noise XK handshake against the server's static
// key (internal/link). The handshake proves the agent holds its
// identity key; the handler then checks the certificate the agent
// sent inside it (chain to the agent's project CA, ClientAuth usage,
// issued by this server and not revoked, key equal to the handshake
// key, host approved), answers with an encrypted welcome, wraps the
// encrypted connection in a yamux server Session, and registers that
// Session in the process-wide AgentLinkService so other API handlers
// can open streams against the agent.
type AgentLinkHandler struct {
	svc       *core.AgentLinkService
	projectCA ProjectCAFunc
	keys      link.KeyResolver
	// allowHost restricts the hostnames agents may bind into the
	// handshake. Nil accepts any.
	allowHost func(string) bool
	// announceKeys lists the server keys a connecting agent should
	// pin, primary first. Nil announces nothing.
	announceKeys func(context.Context) ([]string, error)
	// db is optional; when set, the handler enforces revocation and
	// the approval gate and refreshes the matching hosts row with the
	// agent's latest SysInfo snapshot shortly after each successful
	// link connect. Kept optional so tests that exercise the
	// handshake plumbing don't need a DB.
	db *storage.DB
	// systemBundle, when non-nil, lets the handler reconcile the
	// agent's installed system plugins against the host's
	// baseline_plugin_ids on every connect. Nil disables sync.
	systemBundle fs.FS
	// logs, when set, serves the agents' log forwarding streams.
	// Nil refuses them, and agents stop forwarding on that link.
	logs *logingest.Hub

	// sysCatalog is the enumerate-once snapshot of systemBundle, built
	// lazily on the first connect and reused thereafter (#436).
	sysCatalogOnce sync.Once
	sysCatalog     *systemPluginCatalog
	sysCatalogErr  error

	// onAgentConnect, when set, is called with the agent id after a
	// successful link registration. Wires the resumable runner's
	// agent-connect wake (#432); nil disables it.
	onAgentConnect func(agentID string)

	// draining, when set and true, refuses new links before the
	// WebSocket upgrade with 503, so the agent retries and the load
	// balancer sends it to another replica (#425, drain for #438).
	draining func() bool
}

// WithDraining refuses new links while draining() is true.
func (h *AgentLinkHandler) WithDraining(draining func() bool) *AgentLinkHandler {
	h.draining = draining
	return h
}

// NewAgentLinkHandler builds the handler. keys resolves the server's
// Noise static keys (internal/linkkey in production).
func NewAgentLinkHandler(svc *core.AgentLinkService, projectCA ProjectCAFunc, keys link.KeyResolver) *AgentLinkHandler {
	return &AgentLinkHandler{svc: svc, projectCA: projectCA, keys: keys}
}

// WithDB enables revocation checks, the approval gate and post-connect
// host info refresh. Call this during bootstrap when the DB is
// available; repeated calls replace the handle so wiring is
// idempotent.
func (h *AgentLinkHandler) WithDB(db *storage.DB) *AgentLinkHandler {
	h.db = db
	return h
}

// WithAllowedHosts restricts the server hostnames agents may bind into
// the handshake prologue.
func (h *AgentLinkHandler) WithAllowedHosts(allow func(string) bool) *AgentLinkHandler {
	h.allowHost = allow
	return h
}

// WithAnnouncedKeys makes every welcome carry the server keys agents
// should pin, so a key rotation reaches them over the existing link.
func (h *AgentLinkHandler) WithAnnouncedKeys(fn func(context.Context) ([]string, error)) *AgentLinkHandler {
	h.announceKeys = fn
	return h
}

// WithSystemBundle wires the system-plugin bundle resolved at server
// boot — the operator's <data-dir>/system-plugins/ override, or the
// server binary's prebuilt embed.FS when the override is absent. On
// every successful agent connect the handler spawns a reconciliation
// goroutine that pushes any plugins missing from the agent's runtime
// catalog. nil = sync disabled.
func (h *AgentLinkHandler) WithSystemBundle(bundle fs.FS) *AgentLinkHandler {
	h.systemBundle = bundle
	return h
}

// WithLogHub serves agent log forwarding (STREAM_TYPE_LOG_FORWARD)
// into hub.
func (h *AgentLinkHandler) WithLogHub(hub *logingest.Hub) *AgentLinkHandler {
	h.logs = hub
	return h
}

// WithAgentConnectHook registers fn to run on each successful agent
// connect, after the link is registered (so the agent reads as online).
// The resumable runner uses it to wake jobs that were waiting on the
// agent (#432). Repeated calls replace the hook.
func (h *AgentLinkHandler) WithAgentConnectHook(fn func(agentID string)) *AgentLinkHandler {
	h.onAgentConnect = fn
	return h
}

// linkIdentity is an agent whose link was accepted.
type linkIdentity struct {
	agentID   string
	projectID string
}

// errLinkDenied marks certificate problems that are the agent's fault
// (answered with WelcomeDenied) as opposed to server-side failures.
var errLinkDenied = errors.New("agent link denied")

func denyf(format string, args ...any) error {
	return fmt.Errorf("%w: %s", errLinkDenied, fmt.Sprintf(format, args...))
}

// Handle is the Gin handler: WebSocket upgrade, Noise handshake,
// identity checks, encrypted welcome, then the yamux accept loop. A
// refused agent learns why from the welcome; nothing about the
// refusal travels in clear.
func (h *AgentLinkHandler) Handle(c *gin.Context) {
	linkStart := time.Now()
	if h.draining != nil && h.draining() {
		c.Header("Retry-After", "1")
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "server replica is draining; reconnect"})
		return
	}
	peer, err := link.Accept(c.Writer, c.Request, link.ServerConfig{Keys: h.keys, AllowHost: h.allowHost})
	if err != nil {
		metrics.AgentConnect("handshake_failed")
		log.L.Warn("link.handshake_failed",
			"remote_addr", c.Request.RemoteAddr,
			"client_ip", c.ClientIP(),
			"error", err.Error(),
		)
		return
	}
	id, welcome := h.authorize(c.Request.Context(), peer)
	metrics.AgentConnect(welcome.Status)
	if welcome.Status == link.WelcomeOK {
		welcome.ServerKeys = h.serverKeysToPin(c.Request.Context())
	} else {
		log.L.Warn("link.refused",
			"agent_id", id.agentID,
			"project_id", id.projectID,
			"client_ip", c.ClientIP(),
			"status", welcome.Status,
			"reason", welcome.Message,
		)
	}
	conn, err := peer.Respond(welcome)
	if err != nil || conn == nil {
		return
	}
	h.serveLink(c, conn, id, linkStart)
}

// authorize decides on a peer whose handshake completed.
func (h *AgentLinkHandler) authorize(ctx context.Context, peer *link.Peer) (linkIdentity, link.Welcome) {
	id, err := h.verifyAgentCert(ctx, peer)
	if err != nil {
		if errors.Is(err, errLinkDenied) {
			return id, link.Welcome{Status: link.WelcomeDenied, Message: err.Error()}
		}
		return id, link.Welcome{Status: link.WelcomeError, Message: "server error checking agent certificate"}
	}
	return id, h.approvalVerdict(ctx, id)
}

// verifyAgentCert runs the identity checks on the certificate the
// agent sent inside the handshake.
func (h *AgentLinkHandler) verifyAgentCert(ctx context.Context, peer *link.Peer) (linkIdentity, error) {
	leaf, err := x509.ParseCertificate(peer.Hello.Cert)
	if err != nil {
		return linkIdentity{}, denyf("parse certificate: %v", err)
	}
	agentID, projectID, err := parseAgentSANs(leaf)
	if err != nil {
		return linkIdentity{}, denyf("%v", err)
	}
	id := linkIdentity{agentID: agentID, projectID: projectID}
	pool, err := h.projectCA(ctx, projectID)
	if errors.Is(err, storage.ErrNotFound) {
		return id, denyf("unknown project %q", projectID)
	}
	if err != nil {
		return id, fmt.Errorf("load project CA: %w", err)
	}
	// Verify against this project's CA only: a certificate signed by
	// one project's CA cannot claim another project.
	if _, err := leaf.Verify(x509.VerifyOptions{
		Roots:     pool,
		KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}); err != nil {
		return id, denyf("certificate verification failed: %v", err)
	}
	if err := matchHandshakeKey(leaf, peer.Static); err != nil {
		return id, err
	}
	return id, h.checkIssued(ctx, projectID, leaf)
}

// matchHandshakeKey requires the certificate's Ed25519 key to be the
// key the agent proved in the handshake: otherwise anyone holding a
// copy of a (public) certificate could present it.
func matchHandshakeKey(leaf *x509.Certificate, static []byte) error {
	pub, ok := leaf.PublicKey.(ed25519.PublicKey)
	if !ok {
		return denyf("certificate key is %T, want Ed25519", leaf.PublicKey)
	}
	want, err := link.X25519FromEd25519Public(pub)
	if err != nil {
		return denyf("%v", err)
	}
	if subtle.ConstantTimeCompare(want, static) != 1 {
		return denyf("certificate key does not match the handshake key")
	}
	return nil
}

// checkIssued requires the certificate to be one this server issued
// and has not revoked. Skipped without a DB (handshake-only tests).
func (h *AgentLinkHandler) checkIssued(ctx context.Context, projectID string, leaf *x509.Certificate) error {
	if h.db == nil {
		return nil
	}
	if !leaf.SerialNumber.IsInt64() {
		return denyf("certificate serial out of range")
	}
	row, err := h.db.IssuedCerts().Get(ctx, projectID, leaf.SerialNumber.Int64())
	if errors.Is(err, storage.ErrNotFound) {
		return denyf("certificate serial %s was not issued by this server", leaf.SerialNumber)
	}
	if err != nil {
		return fmt.Errorf("look up issued certificate: %w", err)
	}
	if row.RevokedAt != nil {
		return denyf("certificate serial %s is revoked", leaf.SerialNumber)
	}
	return nil
}

// approvalVerdict applies the approval gate. The cert chain proves
// "this agent_id was issued by the project CA", but issuance happens
// on install-token redeem — a leaked token can clear that bar. The
// operator must have flipped the host to `approved` before the link
// opens; `pending` agents get a recognizable status so the agent can
// drive a friendly retry loop, and `rejected` agents are told to stop.
func (h *AgentLinkHandler) approvalVerdict(ctx context.Context, id linkIdentity) link.Welcome {
	if h.db == nil {
		return link.Welcome{Status: link.WelcomeOK}
	}
	host, err := h.db.Hosts().GetByAgentID(ctx, id.agentID)
	if errors.Is(err, storage.ErrNotFound) {
		// No hosts row was inserted at enroll time (unlikely now that
		// we always Upsert) — accept rather than block; the background
		// SysInfo refresh re-runs Upsert on connect and catches up.
		return link.Welcome{Status: link.WelcomeOK}
	}
	if err != nil {
		log.L.Warn("link.host_lookup_failed", "agent_id", id.agentID, "error", err.Error())
		return link.Welcome{Status: link.WelcomeError, Message: "host lookup failed"}
	}
	if host.ProjectID != id.projectID {
		return link.Welcome{Status: link.WelcomeDenied, Message: "certificate project does not match the host's project"}
	}
	switch host.ApprovalStatus {
	case storage.HostApprovalRejected:
		return link.Welcome{Status: link.WelcomeRejected, Message: "enrollment rejected by administrator"}
	case storage.HostApprovalPending:
		return link.Welcome{Status: link.WelcomePending, Message: "awaiting admin approval; retry later"}
	}
	return link.Welcome{Status: link.WelcomeOK}
}

// serverKeysToPin returns the keys announced in the welcome. Errors
// only cost the agent a key refresh, so they are logged and dropped.
func (h *AgentLinkHandler) serverKeysToPin(ctx context.Context) []string {
	if h.announceKeys == nil {
		return nil
	}
	keys, err := h.announceKeys(ctx)
	if err != nil {
		log.L.Warn("link.announce_keys_failed", "error", err.Error())
		return nil
	}
	return keys
}

// serveLink runs an accepted link: yamux session, registration,
// background host bookkeeping and the stream accept loop.
func (h *AgentLinkHandler) serveLink(c *gin.Context, conn net.Conn, id linkIdentity, linkStart time.Time) {
	agentID, projectID := id.agentID, id.projectID
	sess, err := link.NewServerSession(conn)
	if err != nil {
		_ = conn.Close()
		log.L.Warn("link.yamux_init_failed",
			"agent_id", agentID,
			"project_id", projectID,
			"client_ip", c.ClientIP(),
			"error", err.Error(),
		)
		return
	}
	defer func() { _ = sess.Close() }()

	// Register, displacing any stale prior session. Close the
	// displaced one so its accept loop unwinds.
	linkSessionID, prev := h.svc.Register(agentID, sess)
	sess.SetLinkSessionID(linkSessionID)
	if prev != nil {
		metrics.AgentDisplaced()
		_ = prev.Close()
		log.L.Warn("link.displaced",
			"agent_id", agentID,
			"project_id", projectID,
			"link_session_id", linkSessionID,
		)
	}
	defer func() {
		h.svc.Unregister(agentID, sess)
		log.L.Info("link.unregistered",
			"agent_id", agentID,
			"project_id", projectID,
			"link_session_id", linkSessionID,
			"elapsed_ms", time.Since(linkStart).Milliseconds(),
		)
	}()

	log.L.Info("link.connected",
		"agent_id", agentID,
		"project_id", projectID,
		"link_session_id", linkSessionID,
		"remote_addr", c.Request.RemoteAddr,
		"client_ip", c.ClientIP(),
	)

	// The agent now reads as online in AgentLinkService, so wake any
	// resumable jobs that were waiting for it (#432) before they'd
	// otherwise sit until the slow safety re-check.
	if h.onAgentConnect != nil {
		h.onAgentConnect(agentID)
	}

	if h.db != nil {
		stop := h.startHostBookkeeping(c, sess, id)
		defer stop()
	}
	h.acceptStreams(c, sess, id, linkSessionID, linkStart)
}

// startHostBookkeeping launches the per-link background work and
// returns the function that ends it.
func (h *AgentLinkHandler) startHostBookkeeping(c *gin.Context, sess *link.Session, id linkIdentity) func() {
	agentID, projectID := id.agentID, id.projectID
	// Fire-and-forget: fetch a fresh SysInfo snapshot and upsert the
	// host row so the Web UI reflects this reconnect within a few
	// seconds, then reconcile the agent's installed system plugins
	// against the host's baseline_plugin_ids ∪ mandatory plugins. The
	// refresh runs first, in the same goroutine: it stores the
	// agent's plugin-runtime advertisement (#406), and the reconciler
	// must judge the agent that just connected — e.g. one that was
	// upgraded — not the build it ran last time.
	go func() {
		h.refreshHostFromSysInfo(agentID, projectID)
		if h.systemBundle != nil {
			h.reconcilePlugins(agentID, sess)
			// Rewrite the host control proof now that sys-home-proof
			// has been reconciled. Best-effort; failures are stored on
			// the proof row and retried on the next connect.
			hooks := operations.NewHostHooks(h.db, h.svc)
			hooks.WriteControlProof(agentID, projectID)
			// Refresh the Linux @reboot job from the bootstrap command
			// persisted by the agent, if any.
			hooks.InstallCronReboot(agentID, projectID)
			// Collect the environment inventory and command history now
			// that the mandatory collectors have been reconciled onto the
			// agent. Best-effort; failures never affect the link.
			h.collectHostInventory(agentID, projectID)
		}
	}()
	// Long-lived heartbeat: bump hosts.last_seen_at on a tick so the
	// Web UI's "online" presence dot stays green for the entire
	// lifetime of a quiet link. Stops when the link drops.
	heartbeatCtx, stopHeartbeat := context.WithCancel(c.Request.Context())
	go h.heartbeatHostLastSeen(heartbeatCtx, agentID)

	// Materialise a sessions row so the per-host UI mounts its
	// Terminal / Files tabs and the project-wide Sessions list shows
	// the linked agent. Stamped disconnected_at on the way out so
	// historical queries reflect actual disconnect time.
	sessionID := h.startLiveSession(c, agentID, projectID)
	return func() {
		stopHeartbeat()
		if sessionID != "" {
			h.endLiveSession(sessionID, agentID, projectID)
		}
	}
}

// acceptStreams runs the yamux accept loop until the link ends.
func (h *AgentLinkHandler) acceptStreams(c *gin.Context, sess *link.Session, id linkIdentity, linkSessionID string, linkStart time.Time) {
	for {
		hdr, stream, err := sess.Accept()
		if err != nil {
			h.logLinkEnd(c, id, linkSessionID, linkStart, err)
			return
		}
		log.L.Debug("link.stream_accept",
			"agent_id", id.agentID,
			"project_id", id.projectID,
			"link_session_id", linkSessionID,
			"stream_type", hdr.GetType().String(),
			"correlation_id", hdr.GetCorrelationId(),
		)
		go h.dispatchStream(c.Request.Context(), id, hdr, stream)
	}
}

func (h *AgentLinkHandler) logLinkEnd(c *gin.Context, id linkIdentity, linkSessionID string, linkStart time.Time, err error) {
	fields := []any{
		"agent_id", id.agentID,
		"project_id", id.projectID,
		"link_session_id", linkSessionID,
		"elapsed_ms", time.Since(linkStart).Milliseconds(),
	}
	switch {
	case errors.Is(err, io.EOF):
		metrics.AgentDisconnect("peer_closed")
		log.L.Info("link.disconnected", append(fields, "reason", "peer_eof")...)
	case c.Request.Context().Err() != nil:
		// Shutdown via our own Close: a clean exit.
		metrics.AgentDisconnect("server_closed")
		log.L.Info("link.disconnected", append(fields, "reason", "ctx_cancelled")...)
	default:
		metrics.AgentDisconnect("error")
		log.L.Warn("link.accept_failed", append(fields, "error", err.Error())...)
	}
}

// startLiveSession resolves the host row backing this agent and
// inserts a sessions row with disconnected_at=NULL. Returns the new
// session_id (or "" on any failure — failures are logged and don't
// affect the link, since the live session is purely a UI affordance:
// the actual RPC plumbing keys off agent_id via AgentLinkService).
//
// Two failure paths to be aware of:
//   - host row missing: enroll-time Upsert may not have settled.
//     Skip the insert; the next reconnect picks it up.
//   - session insert fails: log and continue. The link still works,
//     just without UI surfacing.
func (h *AgentLinkHandler) startLiveSession(c *gin.Context, agentID, projectID string) string {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()

	host, err := h.db.Hosts().GetByAgentID(ctx, agentID)
	if err != nil {
		if !errors.Is(err, storage.ErrNotFound) {
			log.Warn("agent link: lookup host for session insert (agent=%s): %v", agentID, err)
		}
		return ""
	}

	sess := &storage.Session{
		ID:          uuid.NewString(),
		ProjectID:   projectID,
		IngressAddr: PublicAddr,
		HostID:      host.ID,
		RemoteAddr:  c.Request.RemoteAddr,
		Version:     "v2",
		ConnectedAt: time.Now().UTC(),
	}
	if err := h.db.Sessions().Insert(ctx, sess); err != nil {
		log.Warn("agent link: insert session (agent=%s host=%s): %v", agentID, host.ID, err)
		return ""
	}
	// Stamp the server-derived egress IP on the host row. The session
	// row already records remote_addr per-connect, but surfacing it on
	// the host means the fleet UI can show "where on the internet is
	// this box" without joining sessions every render. Strip the port
	// (RemoteAddr is host:port). Failure is non-fatal — the link still
	// works, the egress column just stays at the previous value.
	if egress := stripRemotePort(c.Request.RemoteAddr); egress != "" {
		if err := h.db.Hosts().SetEgressIP(ctx, host.ID, egress); err != nil &&
			!errors.Is(err, storage.ErrNotFound) {
			log.Debug("agent link: set egress ip (host=%s): %v", host.ID, err)
		}
	}
	// Audit row: the agent itself is the principal here (no human
	// user is on the request). Captures connect IP for forensic
	// review of "which IP did agent X connect from?".
	pid := projectID
	activity.Record(activity.Input{
		ProjectID:   &pid,
		ActorType:   storage.ActorTypeAgent,
		ActorUser:   agentID,
		ActorIP:     c.ClientIP(),
		ActorUA:     c.Request.UserAgent(),
		Category:    storage.CategorySession,
		Action:      "session.start",
		TargetType:  "agent",
		TargetID:    agentID,
		TargetLabel: host.ID,
		SessionID:   sess.ID,
		At:          sess.ConnectedAt,
	})
	return sess.ID
}

// endLiveSession stamps disconnected_at on the session row started by
// startLiveSession. Decoupled from the request context so a quick
// shutdown (server SIGTERM) still records the disconnect — uses a
// fresh background context with a short bound.
func (h *AgentLinkHandler) endLiveSession(sessionID, agentID, projectID string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	closedAt := time.Now().UTC()
	if err := h.db.Sessions().MarkDisconnected(ctx, sessionID); err != nil {
		log.L.Warn("link.session_record.close_failed",
			"session_record_id", sessionID,
			"error", err.Error(),
		)
		return
	}
	log.L.Info("link.session_record.closed",
		"session_record_id", sessionID,
	)
	// Audit row counterpart to session.start. We deliberately use
	// the package-level recorder (not RecordSystemActivity, which
	// needs a gin ctx) because we're past the request lifecycle.
	pid := projectID
	activity.RecordWithContext(ctx, activity.Input{
		ProjectID:  &pid,
		ActorType:  storage.ActorTypeAgent,
		ActorUser:  agentID,
		Category:   storage.CategorySession,
		Action:     "session.end",
		TargetType: "agent",
		TargetID:   agentID,
		SessionID:  sessionID,
		At:         closedAt,
	})
}

// heartbeatHostLastSeen ticks every hostHeartbeatInterval and bumps
// hosts.last_seen_at for the linked agent. Returns when ctx cancels
// (i.e. the link drops). Cheap one-row UPDATE per tick — keeping the
// interval comfortably under the frontend's 60s online window means
// the presence dot stays green even when no RPC traffic flows.
func (h *AgentLinkHandler) heartbeatHostLastSeen(ctx context.Context, agentID string) {
	t := time.NewTicker(hostHeartbeatInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			if err := h.db.Hosts().TouchLastSeen(ctx, agentID, now); err != nil {
				if errors.Is(err, storage.ErrNotFound) {
					// Enroll-time Upsert may still be in flight on
					// the very first tick after a fresh enrollment;
					// just try again next tick.
					continue
				}
				log.Debug("agent link: heartbeat last_seen for %s: %v", agentID, err)
			}
		}
	}
}

// hostHeartbeatInterval is comfortably below the Web UI's 60s
// online-presence window so a single missed tick (network blip, slow
// SQL write) doesn't flip the dot to grey.
const hostHeartbeatInterval = 20 * time.Second

// dispatchStream serves an agent-initiated stream. Log forwarding is
// the only kind the server handles; anything else gets a StreamReject
// so the agent knows this build doesn't understand the stream.
func (h *AgentLinkHandler) dispatchStream(ctx context.Context, id linkIdentity, hdr *v2pb.StreamHeader, stream io.ReadWriteCloser) {
	defer func() { _ = stream.Close() }()
	if hdr.GetType() == v2pb.StreamType_STREAM_TYPE_LOG_FORWARD {
		h.serveLogStream(ctx, id, stream)
		return
	}
	rej := &v2pb.StreamReject{
		Code:    "unsupported_type",
		Message: fmt.Sprintf("agent link: no handler for %s yet", hdr.Type),
	}
	if err := link.WriteFrame(stream, rej); err != nil {
		log.Warn("agent link: %s reject write for %s: %v", id.agentID, hdr.Type, err)
	}
}

// serveLogStream runs one agent's log forwarding stream until it or
// the link ends.
func (h *AgentLinkHandler) serveLogStream(ctx context.Context, id linkIdentity, stream io.ReadWriter) {
	if h.logs == nil {
		_ = logingest.Reject(stream, "unsupported_type", "log forwarding is not enabled on this server")
		return
	}
	labels, level := h.logStreamContext(ctx, id)
	if err := h.logs.Serve(ctx, stream, labels, level); err != nil && ctx.Err() == nil {
		log.L.Debug("link.log_stream_ended", "agent_id", id.agentID, "project_id", id.projectID, "error", err.Error())
	}
}

// logStreamContext resolves the labels of an agent's forwarded lines
// from the server's own records, and its project's forwarding level.
func (h *AgentLinkHandler) logStreamContext(ctx context.Context, id linkIdentity) (logingest.Labels, logfwd.Level) {
	labels := logingest.Labels{ProjectID: id.projectID, AgentID: id.agentID}
	if h.db == nil {
		return labels, logfwd.DefaultLevel
	}
	if host, err := h.db.Hosts().GetByAgentID(ctx, id.agentID); err == nil {
		labels.HostID, labels.Hostname, labels.AgentVersion = host.ID, host.Hostname, host.BuildVersion
	}
	return labels, projectLogLevel(ctx, h.db, id.projectID)
}

// relabelLogs refreshes the labels of the agent's open log stream
// from the host row just written: the stream can open before the
// reconnect's sys-info refresh lands.
func (h *AgentLinkHandler) relabelLogs(projectID, agentID string, host *storage.Host) {
	if h.logs == nil || host == nil {
		return
	}
	h.logs.Relabel(logingest.Labels{
		ProjectID: projectID, AgentID: agentID,
		HostID: host.ID, Hostname: host.Hostname, AgentVersion: host.BuildVersion,
	})
}

// projectLogLevel is the project's forwarding level, or the default
// when it cannot be read.
func projectLogLevel(ctx context.Context, db *storage.DB, projectID string) logfwd.Level {
	p, err := db.Projects().GetByID(ctx, projectID)
	if err != nil {
		return logfwd.DefaultLevel
	}
	level, err := logfwd.ParseLevel(p.LogForwardLevel)
	if err != nil {
		return logfwd.DefaultLevel
	}
	return level
}

// parseAgentSANs walks the cert's URIs and returns (agent_id, project_id).
// The scheme + path format matches what pki.IssueAgentLeafFromCSR
// writes: platypus://agent/<id> and platypus://project/<id>.
func parseAgentSANs(leaf *x509.Certificate) (string, string, error) {
	var agentID, projectID string
	for _, u := range leaf.URIs {
		if u.Scheme != "platypus" {
			continue
		}
		switch u.Host {
		case "agent":
			agentID = strings.TrimPrefix(u.Path, "/")
		case "project":
			projectID = strings.TrimPrefix(u.Path, "/")
		}
	}
	if agentID == "" {
		return "", "", errors.New("client cert missing platypus://agent/<id> URI SAN")
	}
	if projectID == "" {
		return "", "", errors.New("client cert missing platypus://project/<id> URI SAN")
	}
	return agentID, projectID, nil
}

// RegisterV2AgentLinkRoute mounts the endpoint. No RBAC middleware —
// the Noise handshake plus the agent certificate inside it are the
// credential, and both are verified in-handler.
func RegisterV2AgentLinkRoute(engine *gin.Engine, h *AgentLinkHandler) {
	engine.GET("/api/v1/agent/link", h.Handle)
}

// refreshHostFromSysInfo asks the freshly-connected agent for its
// SysInfo snapshot and merges the result into the hosts row. The
// call is bounded (5s) so a misbehaving agent can't leak a goroutine
// forever. If no host row exists yet for this agent (fresh
// enrollment on an older server, or the enroll-time upsert is still
// in flight) the Upsert will fall through to the insert path.
// reconcilePlugins runs in a goroutine after every successful link
// connect. It fetches the host's baseline_plugin_ids, lists the
// agent's currently-installed plugins, and pushes any missing ones
// from <data_dir>/system-plugins/. Bounded by pluginSyncTimeout so a
// wedged agent doesn't keep an orphan goroutine alive forever.
//
// All failure paths are non-fatal: the link continues serving RPCs;
// missing plugins surface to the UI as humanizeError-translated
// "feature needs plugin X" messages instead.
func (h *AgentLinkHandler) reconcilePlugins(agentID string, sess *link.Session) {
	ctx, cancel := context.WithTimeout(context.Background(), pluginSyncTimeout)
	defer cancel()

	host, err := h.db.Hosts().GetByAgentID(ctx, agentID)
	if err != nil {
		if !errors.Is(err, storage.ErrNotFound) {
			log.L.Warn("plugin sync: lookup host",
				"agent_id", agentID,
				"error", err.Error(),
			)
		}
		// ErrNotFound: enroll-time Upsert hasn't settled yet; the
		// next reconnect will catch up.
		return
	}
	gate := newPluginGate(ctx, h.db, agentID)
	cat, err := h.systemCatalog()
	if err != nil {
		log.L.Warn("plugin sync: system catalog",
			"error", err.Error(),
		)
		return
	}
	gate.catalog = cat
	if err := reconcileSystemPlugins(ctx, sess, agentID, host.PluginSpecs, host.OS, host.Arch, h.systemBundle, gate); err != nil {
		log.L.Warn("plugin sync: reconcile",
			"agent_id", agentID,
			"error", err.Error(),
		)
	}
}

// systemCatalog returns the system-bundle snapshot, enumerating it at
// most once per handler (#436). The bundle is fixed at boot, so every
// connect reuses this instead of re-walking + reparsing manifests.
func (h *AgentLinkHandler) systemCatalog() (*systemPluginCatalog, error) {
	h.sysCatalogOnce.Do(func() {
		if h.systemBundle == nil {
			return
		}
		h.sysCatalog, h.sysCatalogErr = loadSystemPluginCatalog(h.systemBundle)
	})
	return h.sysCatalog, h.sysCatalogErr
}

func (h *AgentLinkHandler) refreshHostFromSysInfo(agentID, projectID string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	resp, err := core.CallAgentRPC(ctx, h.svc, agentID, &v2pb.RpcRequest{
		Payload: &v2pb.RpcRequest_SysInfo{SysInfo: &v2pb.SysInfoRequest{}},
	})
	if err != nil {
		log.Debug("agent link: sys info refresh failed for %s: %v", agentID, err)
		return
	}
	s := resp.GetSysInfo()
	if s == nil {
		return
	}

	machineID := s.MachineId
	fingerprint := s.MachineId
	if fingerprint == "" {
		fingerprint = "fp-agent-" + agentID
		machineID = ""
	} else if strings.HasPrefix(fingerprint, "fp-") {
		machineID = ""
	}

	ident := &storage.HostIdentity{
		ProjectID:   projectID,
		MachineID:   machineID,
		Fingerprint: fingerprint,
		Hostname:    s.Hostname,
		// s.Os is the runtime OS ("linux" / "darwin" / "windows") while
		// s.Platform is the distribution ("ubuntu", "debian", …).
		// host.OS drives OS-targeted system-plugin matching and per-OS UI
		// tabs, so prefer the runtime OS and fall back to platform only
		// when an older plugin doesn't report it.
		OS:              coalesce(s.Os, s.Platform),
		SeenAt:          time.Now().UTC(),
		AgentID:         agentID,
		Arch:            s.Arch,
		Platform:        s.Platform,
		PlatformFamily:  s.PlatformFamily,
		PlatformVersion: s.PlatformVersion,
		KernelVersion:   s.KernelVersion,
		CPUModel:        s.CpuModel,
		NumCPU:          int(s.NumCpu),
		MemTotalBytes:   int64(s.MemTotal),
		CurrentUser:     s.CurrentUser,
		Timezone:        s.Timezone,
		PrimaryIP:       s.PrimaryIp,
		PrimaryMAC:      s.PrimaryMac,
		BootTimeUnix:    int64(s.BootTimeUnix),
		PublicIP:        s.PublicIp,
		PublicIPv4:      s.PublicIpv4,
		PublicIPv6:      s.PublicIpv6,
		BuildVersion:    s.BuildVersion,
		BuildCommit:     s.BuildCommit,
		BuildDate:       s.BuildDate,
		ProtocolVersion: s.ProtocolVersion,
		MachineType:     s.MachineType,
		ChassisType:     s.ChassisType,
		ProductVendor:   s.ProductVendor,
		ProductName:     s.ProductName,
		BIOSVendor:      s.BiosVendor,
		BIOSVersion:     s.BiosVersion,
		GPUSummary:      summarizeGPUs(s.Gpus),
	}
	host, err := h.db.Hosts().Upsert(ctx, ident)
	if err != nil {
		log.Warn("agent link: host upsert failed: agent=%s err=%v", agentID, err)
		return
	}
	h.relabelLogs(projectID, agentID, host)
	if s.GetCpuPercent() > 0 || s.GetMemTotal() > 0 || s.GetDiskTotal() > 0 {
		sampledAt := s.GetSampledAtUnix()
		if sampledAt == 0 {
			sampledAt = time.Now().Unix()
		}
		if err := h.db.Hosts().SetMetricsSnapshot(ctx, &storage.HostMetricsSnapshot{
			HostID:         host.ID,
			ProjectID:      projectID,
			CPUPercent:     s.GetCpuPercent(),
			MemUsedBytes:   int64(s.GetMemUsed()),
			MemTotalBytes:  int64(s.GetMemTotal()),
			DiskUsedBytes:  int64(s.GetDiskUsed()),
			DiskTotalBytes: int64(s.GetDiskTotal()),
			SampledAtUnix:  sampledAt,
		}); err != nil {
			log.Warn("agent link: store metrics snapshot failed: agent=%s err=%v", agentID, err)
		}
	}
	// The agent's own advertisement (#406); absent on agents built
	// before it, which stores NULL = legacy. Sent even when the
	// sys-info plugin failed, so this does not depend on s.Error.
	if err := h.db.Hosts().SetAgentSupport(ctx, agentID, advertisementFromProto(s.GetAgentSupport())); err != nil {
		log.Warn("agent link: store agent support failed: agent=%s err=%v", agentID, err)
	}
}

func coalesce(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// stripRemotePort returns the host portion of a "host:port" remote
// address, leaving plain literals (no port) untouched. Empty / clearly
// malformed input returns "" so callers don't persist garbage.
func stripRemotePort(remote string) string {
	remote = strings.TrimSpace(remote)
	if remote == "" {
		return ""
	}
	if h, _, err := net.SplitHostPort(remote); err == nil {
		return h
	}
	// IPv6 literal without port (already bare) — keep as-is. Any other
	// input that doesn't parse as an IP is dropped on the floor.
	if ip := net.ParseIP(remote); ip != nil {
		return remote
	}
	return ""
}

// summarizeGPUs builds a short "vendor model; vendor model" blurb
// from the first few GPUInfo entries. Empty slices return "". The
// full live list stays in the SysInfo RPC — this denormalized string
// only exists so the hosts list can render a GPU column without
// issuing a per-row RPC.
func summarizeGPUs(gpus []*v2pb.GPUInfo) string {
	const maxEntries = 3
	parts := make([]string, 0, maxEntries)
	for _, g := range gpus {
		if g == nil {
			continue
		}
		label := strings.TrimSpace(strings.TrimSpace(g.Vendor) + " " + strings.TrimSpace(g.Model))
		if label == "" {
			continue
		}
		parts = append(parts, label)
		if len(parts) >= maxEntries {
			break
		}
	}
	return strings.Join(parts, "; ")
}

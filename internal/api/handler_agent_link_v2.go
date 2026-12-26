package api

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authn"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/hostmetrics"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/logingest"
	"github.com/WangYihang/Platypus/internal/metrics"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/pki"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
)

// ProjectCAFunc lives in internal/authn with the CA pool; the alias keeps
// the handler wiring's name.
type ProjectCAFunc = authn.ProjectCAFunc

// AgentLinkHandler serves the link endpoint of the agents: a WebSocket with a
// Noise XK handshake (internal/link), which proves the agent's key through any
// proxy that ends TLS. The handler then checks the certificate: from the CA of
// the agent's project, for ClientAuth, issued here and not revoked, with the
// key of the handshake, for an approved host. It registers the yamux session
// with AgentLinkService, through which others open streams.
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
	// metrics, when set, takes in the agents' usage samples.
	metrics *hostmetrics.Hub
	// pki, when set, renews agent certificates over the link
	// (STREAM_TYPE_CERT_RENEW). Nil answers renewals unavailable.
	pki *pki.Service

	// sysCatalog is the enumerate-once snapshot of systemBundle, built
	// lazily on the first connect and reused thereafter.
	sysCatalogOnce sync.Once
	sysCatalog     *systemPluginCatalog
	sysCatalogErr  error

	// onAgentConnect, when set, is called with the agent id after a
	// successful link registration. Wires the resumable runner's
	// agent-connect wake; nil disables it.
	onAgentConnect func(agentID string)

	// settings says whether hosts may carry others (#595). Nil: no.
	settings *settings.Registry

	// draining, when set and true, refuses new links before the
	// WebSocket upgrade with 503, so the agent retries and the load
	// balancer sends it to another replica (#425, drain for #438).
	draining func() bool

	// ops is built on the first link, after the With* wiring.
	plain bool // --listen-plain

	opsOnce sync.Once
	ops     *operations.Service
}

// WithSettings gives the links the server's settings.
func (h *AgentLinkHandler) WithSettings(reg *settings.Registry) *AgentLinkHandler {
	h.settings = reg
	return h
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

// WithSystemBundle sets the system plugins that a connecting agent gets when
// it lacks them. nil turns that off.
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

// WithMetricsHub takes agents' usage samples (STREAM_TYPE_HOST_METRICS)
// into hub.
func (h *AgentLinkHandler) WithMetricsHub(hub *hostmetrics.Hub) *AgentLinkHandler {
	h.metrics = hub
	return h
}

// WithPlain says that the listener is plain HTTP (--listen-plain), so whoever
// connects is a proxy.
func (h *AgentLinkHandler) WithPlain(plain bool) *AgentLinkHandler {
	h.plain = plain
	return h
}

// WithPKI lets agents renew their certificates over the link
// (STREAM_TYPE_CERT_RENEW) with svc.
func (h *AgentLinkHandler) WithPKI(svc *pki.Service) *AgentLinkHandler {
	h.pki = svc
	return h
}

// WithAgentConnectHook registers fn to run on each successful agent
// connect, after the link is registered (so the agent reads as online).
// The resumable runner uses it to wake jobs that were waiting on the
// agent. Repeated calls replace the hook.
func (h *AgentLinkHandler) WithAgentConnectHook(fn func(agentID string)) *AgentLinkHandler {
	h.onAgentConnect = fn
	return h
}

// operations returns the operations serving links, built once from
// the handler's wiring.
func (h *AgentLinkHandler) operations() *operations.Service {
	h.opsOnce.Do(func() {
		deps := operations.Deps{
			DB: h.db, Links: h.svc, PKI: h.pki, Settings: h.settings,
			AgentLinks: operations.AgentLinkDeps{Logs: h.logs, Metrics: h.metrics, OnConnect: h.onAgentConnect},
		}
		if h.systemBundle != nil {
			deps.AgentLinks.SystemPlugins = h.reconcilePlugins
		}
		h.ops = operations.New(deps)
	})
	return h.ops
}

// EndSessions closes the session rows of the links that ended in the drain.
func (h *AgentLinkHandler) EndSessions(ctx context.Context) error {
	return h.operations().EndSessions(ctx)
}

// Handle serves the agent link: WebSocket, Noise handshake, identity checks,
// encrypted welcome, then the streams. A refused agent learns the reason from
// the welcome, never in clear.
//
// The handshake and the certificate authenticate the agent
// (authn.AgentVerifier); accept_agent_link decides and runs the link.
func (h *AgentLinkHandler) Handle(c *gin.Context) {
	linkStart := time.Now()
	if h.draining != nil && h.draining() {
		c.Header("Retry-After", "1")
		writeCode(c, apierror.CodeUnavailable, "server replica is draining; reconnect")
		return
	}
	peer, err := link.Accept(c.Writer, c.Request, link.ServerConfig{Keys: h.keys, AllowHost: h.allowHost})
	if err != nil {
		metrics.AgentConnect("handshake_failed")
		log.L.Warn("link.handshake_failed",
			"remote_addr", c.Request.RemoteAddr,
			"client_ip", c.ClientIP(),
			"error", fmt.Sprintf("%.500s", err), // may quote headers of any length
		)
		return
	}
	var (
		agent    authz.Agent
		accepted *operations.AgentLink
		welcome  link.Welcome
		ingress  string
	)
	if !h.operations().AcceptTurn(c.Request.Context(), func() {
		if agent, accepted, welcome = h.accept(c, peer); welcome.Status == link.WelcomeOK {
			welcome.ServerKeys = h.serverKeysToPin(c.Request.Context())
			ingress = h.dialled(c.Request.Context(), peer.Host)
		}
	}) {
		welcome = link.Welcome{Status: link.WelcomeError, Message: "the server stops or the agent is gone"}
	}
	metrics.AgentConnect(welcome.Status)
	if welcome.Status != link.WelcomeOK {
		// The certificate may be from anybody.
		log.L.Warn("link.refused",
			"agent_id", fmt.Sprintf("%.200s", agent.AgentID),
			"project_id", fmt.Sprintf("%.200s", agent.ProjectID),
			"client_ip", c.ClientIP(),
			"status", welcome.Status,
			"reason", fmt.Sprintf("%.500s", welcome.Message),
		)
	}
	conn, err := peer.Respond(welcome)
	if err != nil || conn == nil || accepted == nil || welcome.Status != link.WelcomeOK {
		return
	}
	// Remember what the link was let in with, so revoking the
	// certificate or rejecting the host ends it (and the periodic
	// re-check finds it).
	defer accepted.Track(conn)()
	accepted.Serve(c.Request.Context(), conn, operations.AgentLinkPeer{
		RemoteAddr:  c.Request.RemoteAddr,
		ClientIP:    c.ClientIP(),
		UserAgent:   c.Request.UserAgent(),
		Seen:        hostAddress(c.Request, c.ClientIP(), h.plain),
		IngressAddr: ingress,
		Start:       linkStart,
	})
}

// dialled is the address with the host that the agent dialled: the handshake
// tells no port.
func (h *AgentLinkHandler) dialled(ctx context.Context, host string) string {
	if h.settings != nil {
		for _, addr := range h.settings.Addresses(ctx) {
			if link.NormalizeHost(addr) == host {
				return addr
			}
		}
	}
	return host
}

// accept authenticates the agent of a peer whose handshake completed
// and asks operations to let it in. The agent is returned as far as it
// is known, for logging.
func (h *AgentLinkHandler) accept(c *gin.Context, peer *link.Peer) (authz.Agent, *operations.AgentLink, link.Welcome) {
	ctx := c.Request.Context()
	agent, err := authn.NewAgentVerifier(h.projectCA, h.db).Verify(ctx, peer.Hello.Cert, peer.Static)
	switch {
	case errors.Is(err, authn.ErrAgentDenied):
		return agent, nil, link.Welcome{Status: link.WelcomeDenied, Message: err.Error()}
	case err != nil:
		return agent, nil, link.Welcome{Status: link.WelcomeError, Message: "server error checking agent certificate"}
	}
	caller := &operations.Caller{
		Agent:     &agent,
		Origin:    operations.OriginREST,
		IP:        c.ClientIP(),
		UserAgent: c.Request.UserAgent(),
		RequestID: c.GetString("request_id"),
	}
	l, err := h.operations().AcceptAgentLink.Do(ctx, caller,
		&operations.AcceptAgentLinkRequest{Project: agent.ProjectID, AgentID: agent.AgentID, Cert: peer.Hello.Cert, Relay: peer.Hello.Relay, Addresses: peer.Hello.Addresses})
	switch {
	case operations.Refused(err):
		return agent, nil, link.Welcome{Status: link.WelcomeDenied, Message: err.Error()}
	case err != nil:
		log.L.Warn("link.host_lookup_failed", "agent_id", agent.AgentID, "error", err.Error())
		return agent, nil, link.Welcome{Status: link.WelcomeError, Message: "host lookup failed"}
	}
	return agent, l, l.Welcome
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

// RegisterV2AgentLinkRoute mounts the endpoint. No RBAC middleware —
// the Noise handshake plus the agent certificate inside it are the
// credential, and both are verified in-handler.
func RegisterV2AgentLinkRoute(engine *gin.Engine, h *AgentLinkHandler) {
	engine.GET("/api/v1/agent/link", h.Handle)
}

// reconcilePlugins reconciles the agent's installed system plugins
// against its host's baseline (operations calls it after each
// connect, bounded by its own timeout). Failures are logged only: the
// link keeps serving, and missing plugins surface in the UI as
// "feature needs plugin X".
func (h *AgentLinkHandler) reconcilePlugins(ctx context.Context, sess *core.AgentStreams, host *storage.Host) {
	gate := newPluginGate(ctx, h.db, host.AgentID)
	cat, err := h.systemCatalog()
	if err != nil {
		log.L.Warn("plugin sync: system catalog", "error", err.Error())
		return
	}
	gate.catalog = cat
	gate.prepare = func(plan []operations.PlannedPlugin, have map[string]string) *operations.Preparation {
		return operations.BeginPreparation(ctx, h.db, host, sess.LinkSessionID(), plan, have)
	}
	if err := reconcileSystemPlugins(ctx, sess, host.AgentID, host.PluginSpecs, host.OS, host.Arch, h.systemBundle, gate); err != nil {
		log.L.Warn("plugin sync: reconcile", "agent_id", host.AgentID, "error", err.Error())
	}
}

// systemCatalog returns the system-bundle snapshot, enumerating it at
// most once per handler. The bundle is fixed at boot, so every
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

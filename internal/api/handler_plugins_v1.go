package api

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/objstore"
	"github.com/WangYihang/Platypus/internal/operations"
)

// AgentPluginsHandler exposes per-agent plugin lifecycle operations
// over REST: thin adapters over the plugin operations
// (internal/operations), which authorize the caller, reach the agent's
// plugin manager and record the activity.
//
// Per-op flow lives in the sibling files:
//
//	handler_plugins_install.go   POST   .../plugins (streaming install)
//	handler_plugins_readonly.go  GET    .../plugins, GET .../logs (single-frame replies)
//	handler_plugins_mutate.go    DELETE / PATCH .../plugins/:plugin_id
type AgentPluginsHandler struct {
	svc          *core.AgentLinkService
	catalog      MarketplaceCatalog // optional; when nil install_marketplace returns 503
	fetcher      ArtefactFetcher    // optional; defaults to net/http when nil
	systemBundle fs.FS              // optional; when nil install_system returns 503
	// artefacts (optional) caches verified marketplace artefacts; see
	// WithArtefactCache.
	artefacts objstore.Store
	// tasks runs the bulk installs and upgrades; nil: a runner of this
	// handler's own.
	tasks *operations.BulkTasks
	// ops serves the routes; built when they are registered.
	ops *operations.Service
}

// MarketplaceCatalog is the catalog interface install_marketplace
// needs. Defined here as the minimal contract (Get one row by
// plugin_id+version) so the dependency stays one-way: AgentPluginsHandler
// doesn't have to import internal/core/plugin.
type MarketplaceCatalog interface {
	Get(ctx context.Context, pluginID, version string) (MarketplaceRow, bool, error)
}

// MarketplaceRow is the subset of catalog fields the install path
// needs. Carries the fetch URLs + the sha256 the agent verifies +
// the publisher's signing key.
type MarketplaceRow struct {
	PluginID        string
	Version         string
	PublisherKeyID  string
	PublisherPubkey []byte
	WasmURL         string
	SignatureURL    string
	ManifestURL     string
	WasmSHA256Hex   string
}

// ArtefactFetcher is the seam install_marketplace uses to fetch the
// manifest / wasm / signature URLs. Production wires the default
// http.Client; tests substitute an in-memory map keyed by URL.
type ArtefactFetcher interface {
	Fetch(ctx context.Context, url string) ([]byte, error)
}

// NewAgentPluginsHandler binds the handler to the live link registry.
// Constructor lives next to its consumer in main.go so the wiring
// stays grep-able.
func NewAgentPluginsHandler(svc *core.AgentLinkService) *AgentPluginsHandler {
	return &AgentPluginsHandler{svc: svc}
}

// WithMarketplace decorates the handler with the catalog + fetcher
// the install_marketplace endpoint needs. Called from main.go after
// the catalog is constructed; without this the endpoint returns
// 503 "marketplace not configured".
func (h *AgentPluginsHandler) WithMarketplace(catalog MarketplaceCatalog, fetcher ArtefactFetcher) *AgentPluginsHandler {
	h.catalog = catalog
	h.fetcher = fetcher
	return h
}

// WithBulkTasks runs the handler's bulk installs and upgrades on tasks,
// the server's shared runner, which asks the handler's catalog for the
// publisher key listed at each host's turn. Call it after
// WithMarketplace.
func (h *AgentPluginsHandler) WithBulkTasks(tasks *operations.BulkTasks) *AgentPluginsHandler {
	h.tasks = tasks
	tasks.ListedKey = h.listedKey
	return h
}

// pluginReply is an install source's own answer, status and
// {"error": msg}, passed back through the install operation unchanged
// so the routes answer as they always have.
type pluginReply struct {
	status int
	msg    string
}

func (r *pluginReply) Error() string { return r.msg }

func replyf(status int, format string, args ...any) error {
	return &pluginReply{status: status, msg: fmt.Sprintf(format, args...)}
}

// writePluginError writes a plugin operation's error: a refusal as the
// middleware did, an incompatible build as incompatibleJSON (409), a
// build whose publisher key is refused as publisherRefusedJSON (409),
// a scope change that needs approval as scopeChangeJSON (409),
// an install source's answer as is, anything else as {"error": msg}.
func writePluginError(c *gin.Context, err error) {
	if writeOpRefusal(c, err) {
		return
	}
	var inc *operations.PluginIncompatible
	if errors.As(err, &inc) {
		c.JSON(http.StatusConflict, incompatibleJSON{
			Error: inc.Error(), Code: inc.Code, PluginID: inc.PluginID, Version: inc.Version, Missing: inc.Missing,
		})
		return
	}
	var refused *operations.PluginPublisherRefused
	if errors.As(err, &refused) {
		c.JSON(http.StatusConflict, publisherRefusedJSON{
			Error: refused.Error(), Code: refused.Code, PluginID: refused.PluginID, Version: refused.Version, KeyID: refused.KeyID,
		})
		return
	}
	var scope *operations.PluginScopeChangeNeedsApproval
	if errors.As(err, &scope) {
		c.JSON(http.StatusConflict, scopeChangeJSON{
			Error: scope.Error(), Code: operations.CodeScopeChangeNeedsApproval,
			PluginID: scope.Change.PluginID, Version: scope.Change.ToVersion, ScopeChange: scope.Change,
		})
		return
	}
	var reply *pluginReply
	if errors.As(err, &reply) {
		c.JSON(reply.status, gin.H{"error": reply.msg})
		return
	}
	writeOpJSONError(c, err)
}

// RegisterV1AgentPluginRoutes mounts the per-agent plugin endpoints.
// Authentication only: the operations authorize (plugins:read for the
// list, logs and compatibility report, plugins:manage for the
// changes), and the agent must belong to the project. Also mounts
// POST /api/v1/plugins/inspect.
//
// The `:agent_id` path param has to match the existing fs / terminal /
// upgrade routes under the same prefix so Gin's trie doesn't reject
// the registration on startup.
func RegisterV1AgentPluginRoutes(engine *gin.Engine, h *AgentPluginsHandler, rbac *RBAC) {
	h.ops = operations.New(operations.Deps{
		DB: rbac.storage, Links: h.svc, Limiter: rbac.RPCThrottle(), Marketplace: marketplaceCache(rbac.storage), BulkTasks: h.tasks,
	})
	admin := engine.Group("/api/v1/projects/:pid/agents")
	admin.Use(rbac.RequireAuth())
	{
		admin.GET("/:agent_id/plugins", h.List)
		admin.POST("/:agent_id/plugins", h.Install)
		admin.POST("/:agent_id/plugins/install_marketplace", h.InstallFromMarketplace)
		admin.POST("/:agent_id/plugins/install_system", h.InstallFromSystem)
		admin.DELETE("/:agent_id/plugins/:plugin_id", h.Uninstall)
		admin.PATCH("/:agent_id/plugins/:plugin_id", h.Enable)
		admin.GET("/:agent_id/plugins/:plugin_id/logs", h.Logs)
		admin.POST("/:agent_id/plugins/:plugin_id/upgrade_preview", h.UpgradePreview)
		admin.POST("/:agent_id/plugins/:plugin_id/upgrade", h.Upgrade)
		admin.GET("/:agent_id/plugin_compat", h.Compat)
		// One build on many agents (#508); beside the other
		// /agents/bulk routes, but it needs this handler's sources.
		admin.POST("/bulk/install_plugin", h.BulkInstall)
		admin.POST("/bulk/upgrade_plugin", h.BulkUpgrade)
	}
	// Reading a manifest the caller uploads touches no project or
	// agent, so it needs authentication only (#509).
	engine.POST("/api/v1/plugins/inspect", rbac.RequireAuth(), h.Inspect)
}

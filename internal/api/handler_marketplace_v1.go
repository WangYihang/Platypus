package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	corepkg "github.com/WangYihang/Platypus/internal/core/plugin"
	"github.com/WangYihang/Platypus/internal/operations"
)

// MarketplaceHandler exposes the server-side catalog cache over REST:
// read endpoints every authenticated user may call (browsing the
// marketplace) plus a refresh trigger for global admins, so an
// operator doesn't have to wait for the periodic refresh worker to see
// a freshly-published plugin. Thin adapters over the marketplace
// operations (internal/operations).
//
// All endpoints serve from the cache, never from the upstream index
// directly: a slow or down index doesn't degrade the operator UI's
// browsing latency.
type MarketplaceHandler struct {
	catalog *corepkg.Catalog
	// ops serves the routes; built when they are registered.
	ops *operations.Service
}

func NewMarketplaceHandler(catalog *corepkg.Catalog) *MarketplaceHandler {
	return &MarketplaceHandler{catalog: catalog}
}

// Search handles GET /api/v1/marketplace/plugins?q=…. Empty q
// returns everything, sorted by name. Filter is a substring match
// against the plugin's display name, id and description.
func (h *MarketplaceHandler) Search(c *gin.Context) {
	res, err := h.ops.SearchMarketplace.Do(c.Request.Context(), restCaller(c), &operations.SearchMarketplaceRequest{
		Query: c.Query("q"),
	})
	if err != nil {
		writeOpJSONError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"plugins": res.Rows})
}

// Versions handles GET /api/v1/marketplace/plugins/:id/versions.
func (h *MarketplaceHandler) Versions(c *gin.Context) {
	res, err := h.ops.MarketplaceVersions.Do(c.Request.Context(), restCaller(c), &operations.MarketplaceVersionsRequest{
		PluginID: c.Param("id"),
	})
	if err != nil {
		writeOpJSONError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"versions": res.Rows})
}

// Status handles GET /api/v1/marketplace/status. Returns the
// last-sync row so the UI can render "Last refreshed at HH:MM
// (status: ok / http_error / parse_error)", and whether an index is
// configured at all.
func (h *MarketplaceHandler) Status(c *gin.Context) {
	res, err := h.ops.MarketplaceStatus.Do(c.Request.Context(), restCaller(c), &operations.MarketplaceStatusRequest{})
	if err != nil {
		writeOpJSONError(c, err)
		return
	}
	var status any = "never_synced"
	if res.Synced {
		status = res.Status
	}
	c.JSON(http.StatusOK, gin.H{"configured": res.Configured, "status": status})
}

// Refresh handles POST /api/v1/marketplace/refresh. Synchronous, so
// the operator sees the result of their click. The background worker
// (started in main.go) handles periodic refreshes independently.
func (h *MarketplaceHandler) Refresh(c *gin.Context) {
	res, err := h.ops.RefreshMarketplace.Do(c.Request.Context(), restCaller(c), &operations.RefreshMarketplaceRequest{})
	if err != nil {
		writeOpJSONError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"plugin_count": res.Count})
}

// RegisterV1MarketplaceRoutes mounts the four endpoints and the
// project's plugin updates, with
// authentication only: the operations authorize. Browsing (search,
// versions, status) needs nothing more; refresh hits the network and
// rebuilds rows for the whole server, so it needs plugins:manage on
// the server (a global role holding every permission of admin).
func RegisterV1MarketplaceRoutes(engine *gin.Engine, h *MarketplaceHandler, rbac *RBAC) {
	deps := operations.Deps{DB: rbac.storage}
	if h.catalog != nil {
		deps.Marketplace = h.catalog
	}
	h.ops = operations.New(deps)
	g := engine.Group("/api/v1/marketplace")
	g.Use(rbac.RequireAuth())
	{
		g.GET("/plugins", h.Search)
		g.GET("/plugins/:id/versions", h.Versions)
		g.GET("/status", h.Status)
		g.POST("/refresh", h.Refresh)
	}
	// A project's available plugin updates (#475) compare its
	// installed plugins with the index.
	engine.GET("/api/v1/projects/:pid/plugins/updates", rbac.RequireAuth(), h.Updates)
}

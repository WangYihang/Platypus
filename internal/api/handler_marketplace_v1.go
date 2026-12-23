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
//
// @Summary     List the plugins of the marketplace
// @Description By name, each in its newest version.
// @ID          search_marketplace
// @Tags        plugins
// @Produce     json
// @Param       q query string false "Text in the name, ID or description"
// @Success     200 {object} object{plugins=[]corepkg.PluginRow}
// @Failure     503 {object} errorJSON "no marketplace"
// @Security    BearerAuth
// @Router      /api/v1/marketplace/plugins [get]
func (h *MarketplaceHandler) Search(c *gin.Context) {
	res, err := h.ops.SearchMarketplace.Do(c.Request.Context(), restCaller(c), &operations.SearchMarketplaceRequest{
		Query: c.Query("q"),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"plugins": res.Rows})
}

// Versions handles GET /api/v1/marketplace/plugins/:id/versions.
//
// @Summary     List the versions of a marketplace plugin
// @ID          marketplace_versions
// @Tags        plugins
// @Produce     json
// @Param       id path string true "Plugin ID"
// @Success     200 {object} object{versions=[]corepkg.PluginRow}
// @Failure     503 {object} errorJSON "no marketplace"
// @Security    BearerAuth
// @Router      /api/v1/marketplace/plugins/{id}/versions [get]
func (h *MarketplaceHandler) Versions(c *gin.Context) {
	res, err := h.ops.MarketplaceVersions.Do(c.Request.Context(), restCaller(c), &operations.MarketplaceVersionsRequest{
		PluginID: c.Param("id"),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"versions": res.Rows})
}

// Status handles GET /api/v1/marketplace/status. Returns the
// last-sync row so the UI can render "Last refreshed at HH:MM
// (status: ok / http_error / parse_error)", and whether an index is
// configured at all.
//
// @Summary     Say when the marketplace was last refreshed
// @Description status is the text never_synced before the first time. configured is false
// @Description on a server without a marketplace address. official says that it is the official
// @Description directory, official_available that the setting plugins.official_index can turn it on.
// @ID          marketplace_status
// @Tags        plugins
// @Produce     json
// @Success     200 {object} object{configured=bool,official=bool,official_available=bool,status=any}
// @Failure     503 {object} errorJSON "no marketplace"
// @Security    BearerAuth
// @Router      /api/v1/marketplace/status [get]
func (h *MarketplaceHandler) Status(c *gin.Context) {
	res, err := h.ops.MarketplaceStatus.Do(c.Request.Context(), restCaller(c), &operations.MarketplaceStatusRequest{})
	if err != nil {
		writeError(c, err)
		return
	}
	var status any = "never_synced"
	if res.Synced {
		status = res.Status
	}
	c.JSON(http.StatusOK, gin.H{
		"configured": res.Configured, "official": res.Official, "official_available": res.OfficialAvailable, "status": status,
	})
}

// Refresh handles POST /api/v1/marketplace/refresh. Synchronous, so
// the operator sees the result of their click. The background worker
// (started in main.go) handles periodic refreshes independently.
//
// @Summary     Refresh the marketplace now
// @Description Needs plugins:manage on the server.
// @ID          refresh_marketplace
// @Tags        plugins
// @Produce     json
// @Success     200 {object} object{plugin_count=int}
// @Failure     403 {object} deniedJSON "missing plugins:manage"
// @Failure     502 {object} errorJSON "the marketplace did not answer, or not with a valid index"
// @Failure     503 {object} errorJSON "no marketplace"
// @Security    BearerAuth
// @Router      /api/v1/marketplace/refresh [post]
func (h *MarketplaceHandler) Refresh(c *gin.Context) {
	res, err := h.ops.RefreshMarketplace.Do(c.Request.Context(), restCaller(c), &operations.RefreshMarketplaceRequest{})
	if err != nil {
		writeError(c, err)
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

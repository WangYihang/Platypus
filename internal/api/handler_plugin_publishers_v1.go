package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
)

// PluginPublishersHandler serves the server's plugin publisher trust
// list: thin adapters over the publisher operations, which
// need the server permission admin:settings.
type PluginPublishersHandler struct {
	ops *operations.Service
}

// pluginPublishersJSON is the GET /api/v1/plugins/publishers body.
type pluginPublishersJSON struct {
	Publishers []operations.PluginPublisherView `json:"publishers"`
	NextCursor string                           `json:"next_cursor,omitempty"`
}

// trustPublisherRequest is the PUT body: the key (the .pub file
// `platypus-cli plugin keygen` wrote, or its key line) and a display
// name.
type trustPublisherRequest struct {
	Pubkey string `json:"pubkey" binding:"required" example:"RWQf6LRCGA9i53mlYecO4IzT51TGPpvWucNSCh1CBM0QTaLn73Y7GFO3"`
	Name   string `json:"name,omitempty" example:"Example Ltd"`
}

// RegisterV1PluginPublisherRoutes mounts the publisher trust list.
// Authentication only: the operations authorize.
func RegisterV1PluginPublisherRoutes(engine *gin.Engine, rbac *RBAC) {
	h := &PluginPublishersHandler{ops: newRESTOperations(rbac, nil, nil)}
	grp := engine.Group("/api/v1/plugins/publishers")
	grp.Use(rbac.RequireAuth())
	{
		grp.GET("", h.List)
		grp.PUT("/:key_id", h.Trust)
		grp.DELETE("/:key_id", h.Untrust)
	}
}

// List handles GET /api/v1/plugins/publishers.
//
// @Summary     List plugin publisher keys
// @Description The system publisher key first, then every key the server has seen
// @Description (in an install, or reported by an agent) or the marketplace index
// @Description lists, by key id. status is system, trusted, marketplace (listed by
// @Description the index for the plugins in marketplace_plugins) or unknown.
// @Description pubkey is empty for a key known only by id. Paged (?limit=, default 50,
// @Description at most 200; ?cursor=next_cursor). Needs admin:settings.
// @ID          list_plugin_publishers
// @Tags        plugins
// @Produce     json
// @Param       limit  query int    false "Page size"
// @Param       cursor query string false "next_cursor of the previous page"
// @Success     200 {object} pluginPublishersJSON
// @Failure     400 {object} errorJSON "invalid limit or cursor"
// @Failure     403 {object} deniedJSON
// @Security    BearerAuth
// @Router      /api/v1/plugins/publishers [get]
func (h *PluginPublishersHandler) List(c *gin.Context) {
	out, err := h.ops.ListPluginPublishers.Do(c.Request.Context(), restCaller(c), &operations.PluginPublishersRequest{ListPage: listPage(c)})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, pluginPublishersJSON{Publishers: out.Publishers, NextCursor: out.NextCursor})
}

// Trust handles PUT /api/v1/plugins/publishers/:key_id.
//
// @Summary     Trust a plugin publisher key
// @Description Plugins signed by a trusted key install even when unknown publishers
// @Description are not allowed (setting plugins.allow_unknown_publishers). pubkey must
// @Description have key_id; 409 when the server already knows key_id with another key.
// @Description Needs admin:settings; recorded as plugin.publisher.trust.
// @ID          trust_plugin_publisher
// @Tags        plugins
// @Accept      json
// @Produce     json
// @Param       key_id path string                true "Publisher key id (16 hex characters)" example(1fe8b442180f62e7)
// @Param       body   body trustPublisherRequest true "The public key and a display name"
// @Success     200 {object} operations.PluginPublisherView
// @Failure     400 {object} errorJSON
// @Failure     403 {object} deniedJSON
// @Failure     409 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/plugins/publishers/{key_id} [put]
func (h *PluginPublishersHandler) Trust(c *gin.Context) {
	req := &operations.TrustPluginPublisherRequest{KeyID: c.Param("key_id")}
	var body trustPublisherRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		writeUnparsed(c, h.ops.TrustPluginPublisher.Check(c.Request.Context(), restCaller(c), req), "%s", err)
		return
	}
	req.Pubkey, req.Name = body.Pubkey, body.Name
	out, err := h.ops.TrustPluginPublisher.Do(c.Request.Context(), restCaller(c), req)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

// Untrust handles DELETE /api/v1/plugins/publishers/:key_id.
//
// @Summary     Stop trusting a plugin publisher key
// @Description The key stays listed, as unknown. Plugins already installed keep
// @Description running; new installs signed by it are refused unless unknown
// @Description publishers are allowed. Needs admin:settings; recorded as
// @Description plugin.publisher.untrust.
// @ID          untrust_plugin_publisher
// @Tags        plugins
// @Param       key_id path string true "Publisher key id" example(1fe8b442180f62e7)
// @Success     204
// @Failure     403 {object} deniedJSON
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/plugins/publishers/{key_id} [delete]
func (h *PluginPublishersHandler) Untrust(c *gin.Context) {
	_, err := h.ops.UntrustPluginPublisher.Do(c.Request.Context(), restCaller(c),
		&operations.UntrustPluginPublisherRequest{KeyID: c.Param("key_id")})
	if err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

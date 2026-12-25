package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
)

// HostPreparationHandler tells how far the plugins of a host are, and
// installs those that are missing again.
type HostPreparationHandler struct {
	links *AgentLinkHandler
	// fwd sends the request to the replica holding the agent's link. Nil on
	// a single server.
	fwd AgentRequestForwarder
}

// NewHostPreparationHandler builds the handler. links installs the plugins.
func NewHostPreparationHandler(links *AgentLinkHandler) *HostPreparationHandler {
	return &HostPreparationHandler{links: links}
}

// WithForwarder serves hosts whose agent another replica holds.
func (h *HostPreparationHandler) WithForwarder(f AgentRequestForwarder) *HostPreparationHandler {
	h.fwd = f
	return h
}

// Get handles GET /projects/:pid/hosts/:hid/preparation.
//
// @Summary     How far the plugins of a host are
// @Description The newest round in which the server installed plugins on the host: on a new
// @Description host all of them, after an upgrade of the server those that changed. With
// @Description plugins:read also the current step, what failed, and the plugins of the last
// @Description 5 rounds that changed after the number in after; pass next for the rest.
// @ID          host_preparation
// @Tags        hosts
// @Produce     json
// @Param       pid   path  string true  "Project ID"
// @Param       hid   path  string true  "Host ID"
// @Param       after query int    false "Only plugins that changed after this next"
// @Success     200 {object} operations.HostPreparationView
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/preparation [get]
func (h *HostPreparationHandler) Get(c *gin.Context) {
	res, err := h.links.operations().HostPreparation.Do(c.Request.Context(), restCaller(c), &operations.HostPreparationRequest{
		HostTarget: restHostTarget(c), After: int64(parseUintQuery(c, "after", 0)),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

// List handles GET /projects/:pid/preparations.
//
// @Summary     Hosts whose plugins the server installed
// @Description The newest round of each host that has one, the last written first.
// @ID          list_preparations
// @Tags        hosts
// @Produce     json
// @Param       pid   path  string true  "Project ID"
// @Param       limit query int    false "Most hosts (default 50, max 200)"
// @Success     200 {object} operations.PreparedHosts
// @Failure     403 {object} deniedJSON "missing hosts:read"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/preparations [get]
func (h *HostPreparationHandler) List(c *gin.Context) {
	res, err := h.links.operations().ListPreparations.Do(c.Request.Context(), restCaller(c), &operations.ListPreparationsRequest{
		Project: c.Param("pid"), Limit: int(parseUintQuery(c, "limit", 0)),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

// Retry handles POST /projects/:pid/hosts/:hid/preparation/retry.
//
// @Summary     Install the missing plugins of a host again
// @Description Installs the plugins of the server that the host lacks or has in another
// @Description version, and does not wait for it: GET preparation tells how far it is. Does
// @Description nothing while they are being installed already. Needs plugins:manage.
// @ID          retry_preparation
// @Tags        hosts
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Success     202 "started"
// @Failure     403 {object} deniedJSON "missing plugins:manage"
// @Failure     404 {object} errorJSON "no such host, or it is offline"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/preparation/retry [post]
func (h *HostPreparationHandler) Retry(c *gin.Context) {
	res, err := h.links.operations().RetryPreparation.Do(c.Request.Context(), restCaller(c), &operations.RetryPreparationRequest{
		HostTarget: restHostTarget(c),
		Relay:      func(agentID string) bool { return forwardToAgentReplica(c, h.fwd, agentID) },
	})
	if err != nil {
		writeError(c, err)
		return
	}
	if !res.Relayed {
		c.Status(http.StatusAccepted)
	}
}

// RegisterV1HostPreparationRoutes mounts the routes. Authentication only: the
// operations check the permissions.
func RegisterV1HostPreparationRoutes(engine *gin.Engine, h *HostPreparationHandler, rbac *RBAC) {
	g := engine.Group("/api/v1/projects/:pid")
	g.Use(rbac.RequireAuth())
	g.GET("/preparations", h.List)
	g.GET("/hosts/:hid/preparation", h.Get)
	g.POST("/hosts/:hid/preparation/retry", h.Retry)
}

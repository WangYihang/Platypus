package api

import (
	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
)

// Service routes: thin adapters over the operations of
// ops_services.go.

func registerServicesRoutes(g *gin.RouterGroup, h *HostsHandler) {
	g.GET("/hosts/:hid/services", h.GetHostServices)
	g.GET("/hosts/:hid/services/items", h.ListHostServices)
	g.POST("/hosts/:hid/services/refresh", h.RefreshHostServices)
}

// GetHostServices handles GET /projects/:pid/hosts/:hid/services.
//
// @Summary     Failed and restarting services of a host
// @Description What the last collection of the host's services and timers covers: how many there
// @Description are, and which have failed or keep restarting. These findings are not among the
// @Description security findings. A service that failed and ran again between two collections is
// @Description not seen. incomplete and incomplete_reasons say what the collection did not cover.
// @ID          get_host_services
// @Tags        inventory
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Success     200 {object} operations.HostAudit
// @Failure     403 {object} deniedJSON "missing inventory:read"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/services [get]
func (h *HostsHandler) GetHostServices(c *gin.Context) {
	res, err := h.ops.GetHostServices.Do(c.Request.Context(), restCaller(c),
		&operations.HostAuditRequest{HostTarget: restHostTarget(c)})
	writeInventoryResult(c, res, err)
}

// ListHostServices handles GET /projects/:pid/hosts/:hid/services/items.
//
// @Summary     Services and timers of a host
// @Description One page of the services and timers by name, as the last collection found them: the
// @Description state, how and when the last run ended, when it last ended well, and the automatic
// @Description restarts. Command lines and environments are not collected. Of a host with OpenRC
// @Description only the state and the number of restarts are known.
// @ID          list_host_services
// @Tags        inventory
// @Produce     json
// @Param       pid     path  string true  "Project ID"
// @Param       hid     path  string true  "Host ID"
// @Param       type    query []string false "service | timer; may be repeated" collectionFormat(multi)
// @Param       flag    query string false "Only those with this flag: service_failed or service_looping"
// @Param       flagged query bool   false "Only those with any flag"
// @Param       q       query string false "Substring of the name"
// @Param       limit   query int    false "Services per page (default 50, max 200)"
// @Param       cursor  query string false "next_cursor of the previous page"
// @Success     200 {object} operations.AuditItems[hostservices.Service]
// @Failure     400 {object} errorJSON "invalid filter, limit or cursor"
// @Failure     403 {object} deniedJSON "missing inventory:read"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/services/items [get]
func (h *HostsHandler) ListHostServices(c *gin.Context) {
	res, err := h.ops.ListHostServices.Do(c.Request.Context(), restCaller(c), auditItemsRequest(c))
	writeInventoryResult(c, res, err)
}

// RefreshHostServices handles POST /projects/:pid/hosts/:hid/services/refresh.
//
// @Summary     Look at the host's services now
// @Description Runs the collector on the host, stores the result and answers with the number of
// @Description services and timers and the number of findings by severity. Rate limited.
// @ID          refresh_host_services
// @Tags        inventory
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Success     200 {object} operations.AuditRefreshed
// @Success     202 {object} stillReadingJSON "it takes longer, or waits until the server is less busy: the result will be stored, and the inventory status says when"
// @Failure     403 {object} deniedJSON "missing inventory:refresh"
// @Failure     404 {object} errorJSON
// @Failure     409 {object} errorJSON "collector missing, or collection disabled by policy"
// @Failure     429 {object} errorJSON "rate limited"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/services/refresh [post]
func (h *HostsHandler) RefreshHostServices(c *gin.Context) {
	res, err := h.ops.RefreshHostServices.Do(c.Request.Context(), restCaller(c),
		&operations.RefreshRequest{HostTarget: restHostTarget(c)})
	writeInventoryResult(c, res, err)
}

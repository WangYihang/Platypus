package api

import (
	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
)

// Network security routes: thin adapters over the operations of
// ops_audits.go.

func registerNetworkSecurityRoutes(g *gin.RouterGroup, h *HostsHandler) {
	g.GET("/hosts/:hid/network-security", h.GetHostNetworkSecurity)
	g.GET("/hosts/:hid/network-security/items", h.ListHostNetworkSecurity)
	g.POST("/hosts/:hid/network-security/refresh", h.RefreshHostNetworkSecurity)
}

// GetHostNetworkSecurity handles GET /projects/:pid/hosts/:hid/network-security.
//
// @Summary     Host network security
// @Description What the last collection of the host's network security covers: the number of
// @Description items by type, the findings about them, and what could not be looked at. It is
// @Description read from files and the kernel: the host looks nothing up and connects to nothing.
// @Description incomplete and incomplete_reasons say what the collection did not cover.
// @ID          get_host_network_security
// @Tags        inventory
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Success     200 {object} operations.HostAudit
// @Failure     403 {object} deniedJSON "missing inventory:read"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/network-security [get]
func (h *HostsHandler) GetHostNetworkSecurity(c *gin.Context) {
	res, err := h.ops.GetHostNetworkSecurity.Do(c.Request.Context(), restCaller(c),
		&operations.HostAuditRequest{HostTarget: restHostTarget(c)})
	writeInventoryResult(c, res, err)
}

// ListHostNetworkSecurity handles GET /projects/:pid/hosts/:hid/network-security/items.
//
// @Summary     Listeners, firewall, resolvers and certificates
// @Description One page of what listens for others, what the firewall does with the rest, who
// @Description answers DNS questions, and the TLS certificates in the usual places of servers.
// @Description Each item has a type and the field of that name.
// @ID          list_host_network_security
// @Tags        inventory
// @Produce     json
// @Param       pid     path  string true  "Project ID"
// @Param       hid     path  string true  "Host ID"
// @Param       type    query []string false "firewall | listener | resolver | resolver_file | setting | certificate; may be repeated" collectionFormat(multi)
// @Param       flag    query string false "Only items with this flag, e.g. no_firewall"
// @Param       flagged query bool   false "Only items with any flag"
// @Param       q       query string false "Substring of an address and port, a program, a path or a name in a certificate"
// @Param       limit   query int    false "Items per page (default 50, max 200)"
// @Param       cursor  query string false "next_cursor of the previous page"
// @Success     200 {object} operations.AuditItems[networksecurity.Item]
// @Failure     400 {object} errorJSON "invalid filter, limit or cursor"
// @Failure     403 {object} deniedJSON "missing inventory:read"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/network-security/items [get]
func (h *HostsHandler) ListHostNetworkSecurity(c *gin.Context) {
	res, err := h.ops.ListHostNetworkSecurity.Do(c.Request.Context(), restCaller(c), auditItemsRequest(c))
	writeInventoryResult(c, res, err)
}

// RefreshHostNetworkSecurity handles POST /projects/:pid/hosts/:hid/network-security/refresh.
//
// @Summary     Collect the host's network security now
// @Description Runs the collector on the host, stores the result and answers with the number
// @Description of items, the number of findings by severity and what could not be looked at.
// @Description Rate limited.
// @ID          refresh_host_network_security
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
// @Router      /api/v1/projects/{pid}/hosts/{hid}/network-security/refresh [post]
func (h *HostsHandler) RefreshHostNetworkSecurity(c *gin.Context) {
	res, err := h.ops.RefreshHostNetworkSecurity.Do(c.Request.Context(), restCaller(c),
		&operations.RefreshRequest{HostTarget: restHostTarget(c)})
	writeInventoryResult(c, res, err)
}

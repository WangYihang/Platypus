package api

import (
	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
)

// Hardware routes: thin adapters over the operations of
// ops_hardware.go.

func registerHardwareRoutes(g *gin.RouterGroup, h *HostsHandler) {
	g.GET("/hosts/:hid/hardware", h.GetHostHardware)
	g.GET("/hosts/:hid/hardware/items", h.ListHostHardwareItems)
	g.POST("/hosts/:hid/hardware/refresh", h.RefreshHostHardware)
}

// GetHostHardware handles GET /projects/:pid/hosts/:hid/hardware.
//
// @Summary     Host hardware and health
// @Description What the last collection of the host's hardware, kernel modules and boot state
// @Description covers: the number of parts by type, the findings about the host's health, and
// @Description what could not be read. These findings are not among the security findings.
// @Description incomplete and incomplete_reasons say what the collection did not cover.
// @ID          get_host_hardware
// @Tags        inventory
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Success     200 {object} operations.HostAudit
// @Failure     403 {object} deniedJSON "missing inventory:read"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/hardware [get]
func (h *HostsHandler) GetHostHardware(c *gin.Context) {
	res, err := h.ops.GetHostHardware.Do(c.Request.Context(), restCaller(c),
		&operations.HostAuditRequest{HostTarget: restHostTarget(c)})
	writeInventoryResult(c, res, err)
}

// ListHostHardwareItems handles GET /projects/:pid/hosts/:hid/hardware/items.
//
// @Summary     Parts of a host's hardware and kernel
// @Description One page of the parts: the machine, processors, memory, devices, disks, loaded
// @Description kernel modules and the running kernel. The field named by type has the part.
// @Description Serial numbers, UUIDs, module parameters and the kernel command line are masked
// @Description without inventory:secrets; redaction and masked_values say so. No filter looks
// @Description into them.
// @ID          list_host_hardware
// @Tags        inventory
// @Produce     json
// @Param       pid     path  string true  "Project ID"
// @Param       hid     path  string true  "Host ID"
// @Param       type    query []string false "boot | cpu | dimm | memory | node | system | pci | usb | array | disk | module; may be repeated" collectionFormat(multi)
// @Param       flag    query string false "Only parts with this flag, e.g. raid_degraded"
// @Param       flagged query bool   false "Only parts with any flag"
// @Param       q       query string false "Substring of the name: a model, address, disk or module"
// @Param       limit   query int    false "Parts per page (default 50, max 200)"
// @Param       cursor  query string false "next_cursor of the previous page"
// @Success     200 {object} operations.AuditItems[hardware.Part]
// @Failure     400 {object} errorJSON "invalid filter, limit or cursor"
// @Failure     403 {object} deniedJSON "missing inventory:read"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/hardware/items [get]
func (h *HostsHandler) ListHostHardwareItems(c *gin.Context) {
	res, err := h.ops.ListHostHardwareItems.Do(c.Request.Context(), restCaller(c), auditItemsRequest(c))
	writeInventoryResult(c, res, err)
}

// RefreshHostHardware handles POST /projects/:pid/hosts/:hid/hardware/refresh.
//
// @Summary     Collect the host's hardware now
// @Description Runs the collector on the host, stores the result and answers with the number
// @Description of parts, the number of findings by severity and what could not be read. Rate
// @Description limited.
// @ID          refresh_host_hardware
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
// @Router      /api/v1/projects/{pid}/hosts/{hid}/hardware/refresh [post]
func (h *HostsHandler) RefreshHostHardware(c *gin.Context) {
	res, err := h.ops.RefreshHostHardware.Do(c.Request.Context(), restCaller(c),
		&operations.RefreshRequest{HostTarget: restHostTarget(c)})
	writeInventoryResult(c, res, err)
}

package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
)

// Routes of the machines on the networks of the hosts: thin adapters
// over the operations of ops_network_machines.go.

func registerNetworkMachinesRoutes(g *gin.RouterGroup, h *HostsHandler) {
	g.GET("/hosts/:hid/neighbours", h.GetHostNeighbours)
	g.GET("/hosts/:hid/neighbours/items", h.ListHostNeighbours)
	g.POST("/hosts/:hid/neighbours/refresh", h.RefreshHostNeighbours)
	g.GET("/network-machines", h.ListNetworkMachines)
	g.PUT("/network-machines/:mac", h.MarkNetworkMachine)
}

// GetHostNeighbours handles GET /projects/:pid/hosts/:hid/neighbours.
//
// @Summary     Neighbours of a host
// @Description What the last collection of the machines on the host's networks covers: their
// @Description number and what is missing. They come from the kernel's own table of who it spoke
// @Description to lately; nothing was sent into the network. Collected only where the inventory
// @Description policy switches it on. There are no findings. Needs inventory:read.
// @ID          get_host_neighbours
// @Tags        inventory
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Success     200 {object} operations.HostAudit
// @Failure     403 {object} deniedJSON "missing inventory:read"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/neighbours [get]
func (h *HostsHandler) GetHostNeighbours(c *gin.Context) {
	res, err := h.ops.GetHostNeighbours.Do(c.Request.Context(), restCaller(c),
		&operations.HostAuditRequest{HostTarget: restHostTarget(c)})
	writeInventoryResult(c, res, err)
}

// ListHostNeighbours handles GET /projects/:pid/hosts/:hid/neighbours/items.
//
// @Summary     Machines on the networks of a host
// @Description One page of the machines the host spoke to on its networks, by MAC, who answered
// @Description last first: addresses, the host's interface, whether it is a router, and what the
// @Description project knows of it, such as the host that has this MAC. Needs inventory:read.
// @ID          list_host_neighbours
// @Tags        inventory
// @Produce     json
// @Param       pid    path  string true  "Project ID"
// @Param       hid    path  string true  "Host ID"
// @Param       q      query string false "Part of the MAC or of an address"
// @Param       limit  query int    false "Machines per page (default 50, max 200)"
// @Param       cursor query string false "next_cursor of the previous page"
// @Success     200 {object} operations.AuditItems[neighbours.Neighbour]
// @Failure     400 {object} errorJSON "invalid limit or cursor"
// @Failure     403 {object} deniedJSON "missing inventory:read"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/neighbours/items [get]
func (h *HostsHandler) ListHostNeighbours(c *gin.Context) {
	res, err := h.ops.ListHostNeighbours.Do(c.Request.Context(), restCaller(c), auditItemsRequest(c))
	writeInventoryResult(c, res, err)
}

// RefreshHostNeighbours handles POST /projects/:pid/hosts/:hid/neighbours/refresh.
//
// @Summary     Ask a host for its neighbours now
// @Description Reads the host's table of neighbours, stores it, adds the machines to the project's
// @Description list and answers with their number. Nothing is sent into the network. Refused
// @Description unless the inventory policy of the host switches the collection on. Rate limited.
// @Description Needs inventory:refresh.
// @ID          refresh_host_neighbours
// @Tags        inventory
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Success     200 {object} operations.AuditRefreshed
// @Success     202 {object} stillReadingJSON "it takes longer, or waits until the server is less busy: the result will be stored, and the inventory status says when"
// @Failure     403 {object} deniedJSON "missing inventory:refresh"
// @Failure     404 {object} errorJSON
// @Failure     409 {object} errorJSON "not switched on by the policy, or the agent is too old"
// @Failure     429 {object} errorJSON "rate limited"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/neighbours/refresh [post]
func (h *HostsHandler) RefreshHostNeighbours(c *gin.Context) {
	res, err := h.ops.RefreshHostNeighbours.Do(c.Request.Context(), restCaller(c),
		&operations.RefreshRequest{HostTarget: restHostTarget(c)})
	writeInventoryResult(c, res, err)
}

// ListNetworkMachines handles GET /projects/:pid/network-machines.
//
// @Summary     Machines on the networks of a project's hosts
// @Description One page of the machines that hosts of the project spoke to on their networks, by
// @Description MAC: addresses, when and by which host it was seen, and its state, the first that
// @Description applies of agent (a host of the project has the MAC), expected (someone marked it),
// @Description on_server (the server knows it as a host, but not in this project), router, host_address (a host has
// @Description its address but another MAC) and no_agent. Machines that did not speak to a host
// @Description lately are not in it. Needs inventory:read.
// @ID          list_network_machines
// @Tags        inventory
// @Produce     json
// @Param       pid    path  string true  "Project ID"
// @Param       state  query []string false "agent | expected | on_server | router | host_address | no_agent; may be repeated" collectionFormat(multi)
// @Param       q      query string false "Part of the MAC, of an address or of the note"
// @Param       sort   query string false "last_seen (default) | first_seen"
// @Param       desc   query bool   false "Largest first, with sort"
// @Param       limit  query int    false "Machines per page (default 50, max 200)"
// @Param       cursor query string false "next_cursor of the previous page"
// @Success     200 {object} operations.NetworkMachines
// @Failure     400 {object} errorJSON "invalid state, sort, limit or cursor"
// @Failure     403 {object} deniedJSON "missing inventory:read"
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/network-machines [get]
func (h *HostsHandler) ListNetworkMachines(c *gin.Context) {
	res, err := h.ops.ListNetworkMachines.Do(c.Request.Context(), restCaller(c), &operations.NetworkMachinesRequest{
		Project: c.Param("pid"), States: c.QueryArray("state"), Query: c.Query("q"), SortBy: sortBy(c), ListPage: listPage(c),
	})
	writeInventoryResult(c, res, err)
}

// MarkNetworkMachine handles PUT /projects/:pid/network-machines/:mac.
//
// @Summary     Say that a machine is expected
// @Description Marks a machine as expected, with a note of what it is, or takes the mark away. A
// @Description marked machine is not deleted by the retention. Needs hosts:annotate.
// @ID          mark_network_machine
// @Tags        inventory
// @Accept      json
// @Param       pid  path string true "Project ID"
// @Param       mac  path string true "MAC address" example(00:00:5e:00:53:01)
// @Param       body body operations.MarkNetworkMachineRequest true "Mark"
// @Success     204
// @Failure     400 {object} errorJSON
// @Failure     403 {object} deniedJSON "missing hosts:annotate"
// @Failure     404 {object} errorJSON "the project knows no such machine"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/network-machines/{mac} [put]
func (h *HostsHandler) MarkNetworkMachine(c *gin.Context) {
	var req operations.MarkNetworkMachineRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequest(c, "invalid body: %s", err)
		return
	}
	req.Project, req.MAC = c.Param("pid"), c.Param("mac")
	if _, err := h.ops.MarkNetworkMachine.Do(c.Request.Context(), restCaller(c), &req); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

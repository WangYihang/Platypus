package api

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/operations"
)

// Routes of what changed in the inventory (#453): thin adapters over the
// operations of ops_inventory_changes.go.

func registerInventoryChangesRoutes(g *gin.RouterGroup, h *HostsHandler) {
	g.GET("/hosts/:hid/changes", h.ListHostChanges)
	g.GET("/inventory/changes", h.ListInventoryChanges)
}

// queryUnix reads an optional time in Unix seconds.
func queryUnix(c *gin.Context, name string) (int64, error) {
	s := c.Query(name)
	if s == "" {
		return 0, nil
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0, operations.Errorf(apierror.CodeInvalidArgument, "%s must be a time in Unix seconds", name)
	}
	return n, nil
}

func changeFilter(c *gin.Context) (operations.InventoryChangeFilter, error) {
	f := operations.InventoryChangeFilter{
		Kinds: c.QueryArray("kind"), Changes: c.QueryArray("change"), Severities: c.QueryArray("severity"),
		User: c.Query("user"), Query: c.Query("q"),
	}
	var err error
	if f.SinceUnix, err = queryUnix(c, "since"); err != nil {
		return f, err
	}
	f.UntilUnix, err = queryUnix(c, "until")
	return f, err
}

// ListHostChanges handles GET /projects/:pid/hosts/:hid/changes.
//
// @Summary     Changes on a host
// @Description What appeared, went or changed in the host's autostart, containers, environment and SSH audit
// @Description between two collections, the last seen first. It happened between after_at_unix
// @Description and seen_at_unix; who did it is not known. The first collection of a kind is what
// @Description later ones are compared with (since_unix). Commands are masked without
// @Description inventory:secrets. Needs inventory:read.
// @ID          list_host_changes
// @Tags        inventory
// @Produce     json
// @Param       pid      path  string   true  "Project ID"
// @Param       hid      path  string   true  "Host ID"
// @Param       kind     query []string false "autostart | containers | ssh_audit; may be repeated" collectionFormat(multi)
// @Param       change   query []string false "added | removed | changed | many; may be repeated" collectionFormat(multi)
// @Param       severity query []string false "critical | high | medium | low | info: the worst flag of the item; may be repeated" collectionFormat(multi)
// @Param       user     query string   false "Exact name of the user the item belongs to"
// @Param       q        query string   false "Substring of the title, path or user"
// @Param       since    query int      false "Seen at this time or later, Unix seconds"
// @Param       until    query int      false "Seen before this time, Unix seconds"
// @Param       limit    query int      false "Changes per page (default 50, max 200)"
// @Param       cursor   query string   false "next_cursor of the previous page"
// @Success     200 {object} operations.HostInventoryChanges
// @Failure     400 {object} errorJSON "invalid filter, limit or cursor"
// @Failure     403 {object} deniedJSON "missing inventory:read"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/changes [get]
func (h *HostsHandler) ListHostChanges(c *gin.Context) {
	f, err := changeFilter(c)
	if err != nil {
		writeError(c, err)
		return
	}
	res, err := h.ops.ListHostChanges.Do(c.Request.Context(), restCaller(c),
		&operations.HostChangesRequest{HostTarget: restHostTarget(c), InventoryChangeFilter: f, ListPage: listPage(c)})
	writeOpResult(c, http.StatusOK, res, err)
}

// ListInventoryChanges handles GET /projects/:pid/inventory/changes.
//
// @Summary     Changes on the hosts of a project
// @Description As the changes on a host, for all hosts of the project but archived ones. Needs
// @Description inventory:read.
// @ID          list_inventory_changes
// @Tags        inventory
// @Produce     json
// @Param       pid      path  string   true  "Project ID"
// @Param       kind     query []string false "autostart | containers | ssh_audit; may be repeated" collectionFormat(multi)
// @Param       change   query []string false "added | removed | changed | many; may be repeated" collectionFormat(multi)
// @Param       severity query []string false "critical | high | medium | low | info: the worst flag of the item; may be repeated" collectionFormat(multi)
// @Param       user     query string   false "Exact name of the user the item belongs to"
// @Param       q        query string   false "Substring of the title, path or user"
// @Param       since    query int      false "Seen at this time or later, Unix seconds"
// @Param       until    query int      false "Seen before this time, Unix seconds"
// @Param       limit    query int      false "Changes per page (default 50, max 200)"
// @Param       cursor   query string   false "next_cursor of the previous page"
// @Success     200 {object} operations.InventoryChanges
// @Failure     400 {object} errorJSON "invalid filter, limit or cursor"
// @Failure     403 {object} deniedJSON "missing inventory:read"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/inventory/changes [get]
func (h *HostsHandler) ListInventoryChanges(c *gin.Context) {
	f, err := changeFilter(c)
	if err != nil {
		writeError(c, err)
		return
	}
	res, err := h.ops.ListInventoryChanges.Do(c.Request.Context(), restCaller(c),
		&operations.ProjectChangesRequest{Project: c.Param("pid"), InventoryChangeFilter: f, ListPage: listPage(c)})
	writeOpResult(c, http.StatusOK, res, err)
}

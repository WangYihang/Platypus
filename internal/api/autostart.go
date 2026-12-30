package api

import (
	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
)

// Autostart routes: thin adapters over the autostart operations.

func registerAutostartRoutes(g *gin.RouterGroup, h *HostsHandler) {
	g.GET("/hosts/:hid/autostart", h.GetHostAutostart)
	g.GET("/hosts/:hid/autostart/entries", h.ListHostAutostart)
	g.POST("/hosts/:hid/autostart/refresh", h.RefreshHostAutostart)
}

// GetHostAutostart handles GET /projects/:pid/hosts/:hid/autostart.
//
// @Summary     Host autostart inventory
// @Description What the last collection of what starts by itself on the host covers:
// @Description the number of entries by kind, the findings, the files and lines that
// @Description could not be read, and what was left out on purpose. incomplete and
// @Description incomplete_reasons say what the collection did not cover.
// @ID          get_host_autostart
// @Tags        inventory
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Success     200 {object} operations.HostAutostart
// @Failure     403 {object} deniedJSON "missing inventory:read"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/autostart [get]
func (h *HostsHandler) GetHostAutostart(c *gin.Context) {
	res, err := h.ops.GetHostAutostart.Do(c.Request.Context(), restCaller(c),
		&operations.HostAutostartRequest{HostTarget: restHostTarget(c)})
	writeInventoryResult(c, res, err)
}

// ListHostAutostart handles GET /projects/:pid/hosts/:hid/autostart/entries.
//
// @Summary     Host autostart entries
// @Description One page of what starts by itself on the host (cron, at, systemd, init,
// @Description shell startup files, SSH rc files, desktop autostart) and of the sudoers
// @Description rules, as collected. Startup files and scripts come without their text:
// @Description flags name the lines that look suspicious. Commands are masked unless
// @Description the caller holds inventory:secrets.
// @ID          list_host_autostart
// @Tags        inventory
// @Produce     json
// @Param       pid     path  string true  "Project ID"
// @Param       hid     path  string true  "Host ID"
// @Param       kind    query []string false "cron | at | systemd | init | shell | ssh | desktop | sudo; may be repeated" collectionFormat(multi)
// @Param       scope   query string false "system | user"
// @Param       user    query string false "Exact user it runs as; for sudo, who may use it"
// @Param       flag    query string false "Only entries with this flag, e.g. reverse_shell"
// @Param       flagged query bool   false "Only entries with any flag"
// @Param       q       query string false "Substring of the user, name, path or schedule, and of the commands if they are not masked"
// @Param       limit   query int    false "Entries per page (default 50, max 200)"
// @Param       cursor  query string false "next_cursor of the previous page"
// @Success     200 {object} operations.HostAutostartEntries
// @Failure     400 {object} errorJSON "invalid filter, limit or cursor"
// @Failure     403 {object} deniedJSON "missing inventory:read"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/autostart/entries [get]
func (h *HostsHandler) ListHostAutostart(c *gin.Context) {
	res, err := h.ops.ListHostAutostart.Do(c.Request.Context(), restCaller(c), &operations.AutostartListRequest{
		HostTarget: restHostTarget(c), Kinds: c.QueryArray("kind"), Scope: c.Query("scope"), User: c.Query("user"),
		Flag: c.Query("flag"), Flagged: c.Query("flagged") == "true", Query: c.Query("q"), ListPage: listPage(c),
	})
	writeInventoryResult(c, res, err)
}

// RefreshHostAutostart handles POST /projects/:pid/hosts/:hid/autostart/refresh.
//
// @Summary     Collect the host autostart inventory now
// @Description Runs the autostart collector on the host, stores the result and answers
// @Description with the number of entries, the number of findings by severity and what
// @Description could not be read. Rate limited.
// @ID          refresh_host_autostart
// @Tags        inventory
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Success     200 {object} operations.AutostartRefreshed
// @Success     202 {object} stillReadingJSON "it takes longer, or waits until the server is less busy: the result will be stored, and the inventory status says when"
// @Failure     403 {object} deniedJSON "missing inventory:refresh"
// @Failure     404 {object} errorJSON
// @Failure     409 {object} errorJSON "collector missing, or collection disabled by policy"
// @Failure     429 {object} errorJSON "rate limited"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/autostart/refresh [post]
func (h *HostsHandler) RefreshHostAutostart(c *gin.Context) {
	res, err := h.ops.RefreshHostAutostart.Do(c.Request.Context(), restCaller(c),
		&operations.RefreshRequest{HostTarget: restHostTarget(c)})
	writeInventoryResult(c, res, err)
}

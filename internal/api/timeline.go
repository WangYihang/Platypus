package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
)

// ListHostTimeline handles GET /projects/:pid/hosts/:hid/timeline (#468).
//
// @Summary     Timeline of a host
// @Description What happened on the host and to it, newest first: changes, logins, commands,
// @Description connections of its agent, alerts, and what people did through Platypus. Needs
// @Description hosts:read; each source also needs its own permission. sources lists them all, and
// @Description what each needs. One that the caller may not read is left out, or refused when asked
// @Description for by name. Rows are as in the source's own list, masked in the same way.
// @ID          list_host_timeline
// @Tags        hosts
// @Produce     json
// @Param       pid      path  string   true  "Project ID"
// @Param       hid      path  string   true  "Host ID"
// @Param       source   query []string false "changes | logins | failed_logins | commands | connections | alerts | platypus; may be repeated. Default: all that may be read but failed_logins" collectionFormat(multi)
// @Param       severity query []string false "critical | high | medium | low | info; may be repeated. Leaves only changes and alerts" collectionFormat(multi)
// @Param       kind     query []string false "autostart | containers | environment | ssh_audit; may be repeated. Leaves only changes" collectionFormat(multi)
// @Param       change   query []string false "added | removed | changed | many; may be repeated. Leaves only changes" collectionFormat(multi)
// @Param       user     query string   false "Exact name: the account of a login or command, the owner of a changed item, or a Platypus user. Leaves out connections and alerts"
// @Param       q        query string   false "Substring. Looks at the 30 days before until unless since is given"
// @Param       since    query int      false "At this time or later, Unix seconds"
// @Param       until    query int      false "Before this time, Unix seconds (default: 5 minutes from now)"
// @Param       limit    query int      false "Events per page (default 50, max 200)"
// @Param       cursor   query string   false "next_cursor of the previous page"
// @Success     200 {object} operations.HostTimeline
// @Failure     400 {object} errorJSON "invalid filter, limit or cursor"
// @Failure     403 {object} deniedJSON "missing hosts:read, or what a source that was asked for needs"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/timeline [get]
func (h *HostsHandler) ListHostTimeline(c *gin.Context) {
	req := &operations.HostTimelineRequest{
		HostTarget: restHostTarget(c), Sources: c.QueryArray("source"), Severities: c.QueryArray("severity"),
		Kinds: c.QueryArray("kind"), Changes: c.QueryArray("change"),
		User: c.Query("user"), Query: c.Query("q"), ListPage: listPage(c),
	}
	var err error
	if req.SinceUnix, err = queryUnix(c, "since"); err != nil {
		writeError(c, err)
		return
	}
	if req.UntilUnix, err = queryUnix(c, "until"); err != nil {
		writeError(c, err)
		return
	}
	res, err := h.ops.ListHostTimeline.Do(c.Request.Context(), restCaller(c), req)
	writeOpResult(c, http.StatusOK, res, err)
}

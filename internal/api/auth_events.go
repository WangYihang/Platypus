package api

import (
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
)

// Login timeline routes: thin adapters over the login event
// operations.

func registerAuthEventRoutes(g *gin.RouterGroup, h *HostsHandler) {
	g.GET("/hosts/:hid/auth-events", h.ListAuthEvents)
	g.GET("/hosts/:hid/auth-events/summary", h.GetAuthEventsSummary)
	g.POST("/hosts/:hid/auth-events/refresh", h.RefreshAuthEvents)
	g.GET("/inventory/auth-events/search", h.SearchAuthEvents)
	g.GET("/inventory/auth-events/export", h.ExportAuthEvents)
}

// queryInt reads an optional integer; ok is false after answering 400.
func queryInt(c *gin.Context, name string) (n int64, ok bool) {
	raw := c.Query(name)
	if raw == "" {
		return 0, true
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		badRequest(c, "%s must be an integer", name)
	}
	return n, err == nil
}

func authEventFilter(c *gin.Context) (f operations.AuthEventFilter, ok bool) {
	f = operations.AuthEventFilter{
		Kind: c.Query("kind"), Result: c.Query("result"), User: c.Query("user"), Remote: c.Query("remote"), Source: c.Query("source"),
	}
	if f.Since, ok = queryInt(c, "since"); ok {
		f.Until, ok = queryInt(c, "until")
	}
	return f, ok
}

// ListAuthEvents handles GET /projects/:pid/hosts/:hid/auth-events.
//
// @Summary     Host login timeline
// @Description One page of the host's logins, failed logins, sudo, su, boots and
// @Description shutdowns, newest first. An event that two logs have is listed once,
// @Description with both in sources. coverage, on the first page, says since when the
// @Description timeline is complete. Names typed in failed logins that are no account
// @Description may be passwords and are hidden unless the caller holds
// @Description inventory:secrets; commands are masked as in the command history.
// @ID          list_auth_events
// @Tags        inventory
// @Produce     json
// @Param       pid    path  string true  "Project ID"
// @Param       hid    path  string true  "Host ID"
// @Param       kind   query string false "Only this kind of event, e.g. login, login_failed or sudo"
// @Param       result query string false "success | failure"
// @Param       user   query string false "Exact user name"
// @Param       remote query string false "Exact remote address or host name"
// @Param       source query string false "wtmp | btmp | journal | auth_log; lists every record of that log"
// @Param       since  query int    false "Only events at or after this Unix time"
// @Param       until  query int    false "Only events at or before this Unix time"
// @Param       limit  query int    false "Events per page (default 50, max 200)"
// @Param       cursor query string false "next_cursor of the previous page"
// @Success     200 {object} operations.HostAuthEvents
// @Failure     400 {object} errorJSON "invalid filter, limit or cursor"
// @Failure     403 {object} deniedJSON "missing inventory:history"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/auth-events [get]
func (h *HostsHandler) ListAuthEvents(c *gin.Context) {
	f, ok := authEventFilter(c)
	if !ok {
		return
	}
	res, err := h.ops.ListAuthEvents.Do(c.Request.Context(), restCaller(c),
		&operations.HostAuthEventsRequest{HostTarget: restHostTarget(c), AuthEventFilter: f, ListPage: listPage(c)})
	writeInventoryResult(c, res, err)
}

// GetAuthEventsSummary handles GET /projects/:pid/hosts/:hid/auth-events/summary.
//
// @Summary     Host login summary
// @Description Events per day (UTC) and kind, the addresses and names with the most
// @Description failed logins, who was logged in at the last collection, each user's
// @Description last login, and since when the timeline is complete. Failed logins with
// @Description a hidden name are only counted.
// @ID          get_auth_events_summary
// @Tags        inventory
// @Produce     json
// @Param       pid  path  string true  "Project ID"
// @Param       hid  path  string true  "Host ID"
// @Param       days query int    false "Days to count, today included (default 30, max 365)"
// @Success     200 {object} operations.AuthEventsSummary
// @Failure     400 {object} errorJSON "invalid days"
// @Failure     403 {object} deniedJSON "missing inventory:history"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/auth-events/summary [get]
func (h *HostsHandler) GetAuthEventsSummary(c *gin.Context) {
	days, ok := queryInt(c, "days")
	if !ok {
		return
	}
	res, err := h.ops.GetAuthEventsSummary.Do(c.Request.Context(), restCaller(c),
		&operations.AuthEventsSummaryRequest{HostTarget: restHostTarget(c), Days: int(days)})
	writeInventoryResult(c, res, err)
}

// RefreshAuthEvents handles POST /projects/:pid/hosts/:hid/auth-events/refresh.
//
// @Summary     Collect the host's login events now
// @Description Reads what is new in the host's login records and logs and answers with
// @Description the number of new events, since when the timeline is complete, and what
// @Description could not be read. Rate limited.
// @ID          refresh_auth_events
// @Tags        inventory
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Success     200 {object} operations.AuthEventsRefreshed
// @Success     202 {object} stillReadingJSON "it takes longer, or waits until the server is less busy: the result will be stored, and the inventory status says when"
// @Failure     403 {object} deniedJSON "missing inventory:refresh"
// @Failure     404 {object} errorJSON
// @Failure     409 {object} errorJSON "collector missing, or collection disabled by policy"
// @Failure     429 {object} errorJSON "rate limited"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/auth-events/refresh [post]
func (h *HostsHandler) RefreshAuthEvents(c *gin.Context) {
	res, err := h.ops.RefreshAuthEvents.Do(c.Request.Context(), restCaller(c),
		&operations.RefreshRequest{HostTarget: restHostTarget(c)})
	writeInventoryResult(c, res, err)
}

func authEventSearchRequest(c *gin.Context) (*operations.AuthEventSearchRequest, bool) {
	f, ok := authEventFilter(c)
	return &operations.AuthEventSearchRequest{
		Project: c.Param("pid"), HostIDs: c.QueryArray("host"), AuthEventFilter: f,
		Fingerprint: c.Query("fingerprint"), ListPage: listPage(c),
	}, ok
}

// SearchAuthEvents handles GET /projects/:pid/inventory/auth-events/search.
//
// @Summary     Search login events across a project
// @Description The login events of the project's hosts that are not archived, newest
// @Description first, hidden and masked as in the per-host timeline. A hidden name is
// @Description not found by the user filter either.
// @ID          search_auth_events
// @Tags        inventory
// @Produce     json
// @Param       pid         path  string true  "Project ID"
// @Param       host        query []string false "Limit to these host IDs (repeatable)" collectionFormat(multi)
// @Param       kind        query string false "Only this kind of event, e.g. login, login_failed or sudo"
// @Param       result      query string false "success | failure"
// @Param       user        query string false "Exact user name"
// @Param       remote      query string false "Exact remote address or host name"
// @Param       source      query string false "wtmp | btmp | journal | auth_log; lists every record of that log"
// @Param       fingerprint query string false "Exact SHA256 fingerprint of the SSH key used"
// @Param       since       query int    false "Only events at or after this Unix time"
// @Param       until       query int    false "Only events at or before this Unix time"
// @Param       limit       query int    false "Events per page (default 50, max 200)"
// @Param       cursor      query string false "next_cursor of the previous page"
// @Success     200 {object} operations.AuthEventSearchResult
// @Failure     400 {object} errorJSON "invalid filter, limit or cursor"
// @Failure     403 {object} deniedJSON "missing inventory:history"
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/inventory/auth-events/search [get]
func (h *HostsHandler) SearchAuthEvents(c *gin.Context) {
	req, ok := authEventSearchRequest(c)
	if !ok {
		return
	}
	res, err := h.ops.SearchAuthEvents.Do(c.Request.Context(), restCaller(c), req)
	writeInventoryResult(c, res, err)
}

// ExportAuthEvents handles GET /projects/:pid/inventory/auth-events/export.
//
// @Summary     Export login events
// @Description The auth-events/search query with a larger bound, downloaded as an
// @Description attachment. format=csv (default) or json, the same shape as the search.
// @Description X-Inventory-Truncated says whether there are more, and
// @Description X-Inventory-Next-Cursor is then the cursor to go on with. Rate limited.
// @ID          export_auth_events
// @Tags        inventory
// @Produce     json
// @Produce     text/csv
// @Param       pid         path  string true  "Project ID"
// @Param       format      query string false "csv (default) | json"
// @Param       host        query []string false "Limit to these host IDs (repeatable)" collectionFormat(multi)
// @Param       kind        query string false "Only this kind of event, e.g. login, login_failed or sudo"
// @Param       result      query string false "success | failure"
// @Param       user        query string false "Exact user name"
// @Param       remote      query string false "Exact remote address or host name"
// @Param       source      query string false "wtmp | btmp | journal | auth_log; lists every record of that log"
// @Param       fingerprint query string false "Exact SHA256 fingerprint of the SSH key used"
// @Param       since       query int    false "Only events at or after this Unix time"
// @Param       until       query int    false "Only events at or before this Unix time"
// @Param       limit       query int    false "Max rows (default and cap: 10000)"
// @Param       cursor      query string false "X-Inventory-Next-Cursor of the previous export"
// @Success     200 {object} operations.AuthEventSearchResult
// @Failure     400 {object} errorJSON "invalid format, filter, limit or cursor"
// @Failure     403 {object} deniedJSON "missing inventory:history"
// @Failure     404 {object} errorJSON "no such project"
// @Failure     429 {object} errorJSON "rate limited"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/inventory/auth-events/export [get]
func (h *HostsHandler) ExportAuthEvents(c *gin.Context) {
	format, ok := exportFormat(c)
	if !ok {
		return
	}
	req, ok := authEventSearchRequest(c)
	if !ok {
		return
	}
	file := newExportFile(format, "events", []string{
		"host_id", "hostname", "time", "kind", "success", "user", "user_hidden", "target_user", "target_group",
		"remote_ip", "remote_host", "remote_port", "service", "tty", "pid", "method", "key_fingerprint", "count",
		"session_ended", "session_end", "cwd", "command", "reason", "sources", "flags", "sum_from",
	}, authEventRow)
	req.Each = file.add
	res, err := h.ops.ExportAuthEvents.Do(c.Request.Context(), restCaller(c), req)
	if err != nil {
		writeError(c, err)
		return
	}
	c.Header("X-Inventory-Truncated", strconv.FormatBool(res.NextCursor != ""))
	if res.NextCursor != "" {
		c.Header("X-Inventory-Next-Cursor", res.NextCursor)
	}
	attachment(c, "auth-events", format)
	file.send(c, res)
}

func authEventRow(e *operations.AuthEventView) []string {
	success, ended, end := "", "", ""
	if e.Success != nil {
		success = strconv.FormatBool(*e.Success)
	}
	if e.Session != nil {
		ended, end = microRFC3339(e.Session.EndedUs), e.Session.End
	}
	sumFrom := ""
	if e.SumFromUs != 0 {
		sumFrom = microRFC3339(e.SumFromUs)
	}
	return []string{
		e.HostID, e.Hostname, microRFC3339(e.TsUs), e.Kind, success, e.User, strconv.FormatBool(e.UserHidden), e.TargetUser, e.TargetGroup,
		e.RemoteIP, e.RemoteHost, optInt(e.RemotePort), e.Service, e.TTY, optInt(e.PID), e.Method, e.KeyFingerprint, optInt(e.Count),
		ended, end, e.Cwd, e.Command, e.Reason, strings.Join(e.Sources, " "), strings.Join(e.Flags, " "), sumFrom,
	}
}

func microRFC3339(us int64) string { return time.UnixMicro(us).UTC().Format(time.RFC3339Nano) }

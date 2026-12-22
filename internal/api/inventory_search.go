package api

import (
	"encoding/csv"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
)

// Fleet-wide inventory search and export (#464): thin adapters over
// the search_* and export_* operations.

func registerInventorySearchRoutes(g *gin.RouterGroup, h *HostsHandler) {
	g.GET("/inventory/env/search", h.SearchEnvironment)
	g.GET("/inventory/env/export", h.ExportEnvironment)
	g.GET("/inventory/command-history/search", h.SearchCommandHistory)
	g.GET("/inventory/command-history/export", h.ExportCommandHistory)
}

func envSearchRequest(c *gin.Context) *operations.EnvSearchRequest {
	return &operations.EnvSearchRequest{
		Project: c.Param("pid"),
		HostIDs: c.QueryArray("host"),
		Name:    c.Query("name"),
		Value:   c.Query("value"),
		Exact:   c.Query("exact") == "true" || c.Query("exact") == "1",
		Source:  c.Query("source"),
		Cursor:  c.Query("cursor"),
		Limit:   parsePositiveInt(c.Query("limit"), 0),
	}
}

func historySearchRequest(c *gin.Context) *operations.HistorySearchRequest {
	return &operations.HistorySearchRequest{
		Project:   c.Param("pid"),
		HostIDs:   c.QueryArray("host"),
		User:      c.Query("user"),
		Shell:     c.Query("shell"),
		Query:     c.Query("q"),
		SinceUnix: int64(parsePositiveInt(c.Query("since"), 0)),
		UntilUnix: int64(parsePositiveInt(c.Query("until"), 0)),
		Offset:    parsePositiveInt(c.Query("offset"), 0),
		Limit:     parsePositiveInt(c.Query("limit"), 0),
	}
}

// SearchEnvironment handles GET /projects/:pid/inventory/env/search.
//
// @Summary     Search environment variables across a project
// @Description Matches environment variables over the project's live hosts, under
// @Description the same permissions and redaction as the per-host view. Matching
// @Description runs on the redacted text, so it never reveals more than the caller
// @Description could read on the host.
// @ID          search_environment
// @Tags        inventory
// @Produce     json
// @Param       pid    path  string true  "Project ID"
// @Param       host   query []string false "Limit to these host IDs (repeatable)" collectionFormat(multi)
// @Param       name   query string false "Match variable name (substring unless exact)"
// @Param       value  query string false "Match value (substring unless exact)"
// @Param       exact  query bool   false "Require exact matches"
// @Param       source query string false "process | file"
// @Param       limit  query int    false "Rows per page (default 200)"
// @Param       cursor query string false "next_cursor of the previous page"
// @Success     200 {object} operations.EnvSearchResult
// @Failure     400 {object} errorJSON "invalid limit or cursor"
// @Failure     403 {object} deniedJSON "missing inventory:read"
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/inventory/env/search [get]
func (h *HostsHandler) SearchEnvironment(c *gin.Context) {
	res, err := h.ops.SearchEnvironment.Do(c.Request.Context(), restCaller(c), envSearchRequest(c))
	if err != nil {
		writeError(c, err)
		return
	}
	writeInventoryJSON(c, res)
}

// SearchCommandHistory handles GET /projects/:pid/inventory/command-history/search.
//
// @Summary     Search command history across a project
// @Description Matches command history over the project's live hosts, newest first,
// @Description under inventory:history and each host's redaction. Entries matched
// @Description only inside a masked part are withheld and excluded from the total.
// @ID          search_command_history
// @Tags        inventory
// @Produce     json
// @Param       pid    path  string true  "Project ID"
// @Param       host   query []string false "Limit to these host IDs (repeatable)" collectionFormat(multi)
// @Param       user   query string false "Only this user's history"
// @Param       shell  query string false "Only this shell"
// @Param       q      query string false "Match a command substring"
// @Param       since  query int    false "Only entries at or after this Unix time"
// @Param       until  query int    false "Only entries at or before this Unix time"
// @Param       offset query int    false "Rows to skip (default 0)"
// @Param       limit  query int    false "Max rows (default 200)"
// @Success     200 {object} operations.HistorySearchResult
// @Failure     403 {object} deniedJSON "missing inventory:history"
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/inventory/command-history/search [get]
func (h *HostsHandler) SearchCommandHistory(c *gin.Context) {
	res, err := h.ops.SearchCommandHistory.Do(c.Request.Context(), restCaller(c), historySearchRequest(c))
	if err != nil {
		writeError(c, err)
		return
	}
	writeInventoryJSON(c, res)
}

// exportFormat reads ?format=, json or csv (the default).
func exportFormat(c *gin.Context) (string, bool) {
	switch f := c.DefaultQuery("format", "csv"); f {
	case "csv", "json":
		return f, true
	}
	badRequest(c, "format must be csv or json")
	return "", false
}

func attachment(c *gin.Context, kind, format string) {
	attachmentNamed(c, "inventory-"+kind+"-"+c.Param("pid"), format, time.Now())
}

// attachmentNamed makes the answer a download called base, at and
// the format.
func attachmentNamed(c *gin.Context, base, format string, at time.Time) {
	name := fmt.Sprintf("%s-%s.%s", base, at.UTC().Format("20060102T150405Z"), format)
	c.Header("Content-Disposition", `attachment; filename="`+strings.Map(safeFilenameRune, name)+`"`)
}

func safeFilenameRune(r rune) rune {
	if r == '"' || r == '\\' || r == '/' || r < 0x20 || r == 0x7f {
		return '_'
	}
	return r
}

// ExportEnvironment handles GET /projects/:pid/inventory/env/export.
//
// @Summary     Export environment-variable matches
// @Description The env/search query with a larger bound, downloaded as an
// @Description attachment. format=csv (default) streams CSV; format=json returns the
// @Description same shape as the search. X-Inventory-Truncated reports whether the
// @Description bound cut the scan short. Rate limited.
// @ID          export_environment
// @Tags        inventory
// @Produce     json
// @Produce     text/csv
// @Param       pid    path  string true  "Project ID"
// @Param       format query string false "csv (default) | json"
// @Param       host   query []string false "Limit to these host IDs (repeatable)" collectionFormat(multi)
// @Param       name   query string false "Match variable name (substring unless exact)"
// @Param       value  query string false "Match value (substring unless exact)"
// @Param       exact  query bool   false "Require exact matches"
// @Param       source query string false "process | file"
// @Param       limit  query int    false "Max rows (default and cap: the search maximum)"
// @Success     200 {object} operations.EnvSearchResult
// @Failure     400 {object} errorJSON "format must be csv or json"
// @Failure     403 {object} deniedJSON "missing inventory:read"
// @Failure     404 {object} errorJSON "no such project"
// @Failure     429 {object} errorJSON "rate limited"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/inventory/env/export [get]
func (h *HostsHandler) ExportEnvironment(c *gin.Context) {
	format, ok := exportFormat(c)
	if !ok {
		return
	}
	res, err := h.ops.ExportEnvironment.Do(c.Request.Context(), restCaller(c), envSearchRequest(c))
	if err != nil {
		writeError(c, err)
		return
	}
	c.Header("X-Inventory-Truncated", strconv.FormatBool(res.Truncated))
	attachment(c, "env", format)
	if format == "json" {
		writeInventoryJSON(c, res)
		return
	}
	rows := make([][]string, 0, len(res.Matches)+1)
	rows = append(rows, []string{"host_id", "hostname", "source", "pid", "process", "path", "user", "name", "value", "collected_at"})
	for _, m := range res.Matches {
		rows = append(rows, []string{
			m.HostID, m.Hostname, m.Source, optInt(int64(m.PID)), m.Process, m.Path, m.User, m.Name, m.Value, unixRFC3339(m.CollectedAtUnix),
		})
	}
	writeCSV(c, rows)
}

// ExportCommandHistory handles GET /projects/:pid/inventory/command-history/export.
//
// @Summary     Export command-history matches
// @Description The command-history/search query with a larger bound, downloaded as
// @Description an attachment. format=csv (default) streams CSV; format=json returns
// @Description the same shape as the search. X-Inventory-Total reports the match
// @Description count. Rate limited.
// @ID          export_command_history
// @Tags        inventory
// @Produce     json
// @Produce     text/csv
// @Param       pid    path  string true  "Project ID"
// @Param       format query string false "csv (default) | json"
// @Param       host   query []string false "Limit to these host IDs (repeatable)" collectionFormat(multi)
// @Param       user   query string false "Only this user's history"
// @Param       shell  query string false "Only this shell"
// @Param       q      query string false "Match a command substring"
// @Param       since  query int    false "Only entries at or after this Unix time"
// @Param       until  query int    false "Only entries at or before this Unix time"
// @Param       offset query int    false "Rows to skip (default 0)"
// @Param       limit  query int    false "Max rows (default and cap: the search maximum)"
// @Success     200 {object} operations.HistorySearchResult
// @Failure     400 {object} errorJSON "format must be csv or json"
// @Failure     403 {object} deniedJSON "missing inventory:history"
// @Failure     404 {object} errorJSON "no such project"
// @Failure     429 {object} errorJSON "rate limited"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/inventory/command-history/export [get]
func (h *HostsHandler) ExportCommandHistory(c *gin.Context) {
	format, ok := exportFormat(c)
	if !ok {
		return
	}
	res, err := h.ops.ExportCommandHistory.Do(c.Request.Context(), restCaller(c), historySearchRequest(c))
	if err != nil {
		writeError(c, err)
		return
	}
	c.Header("X-Inventory-Total", strconv.Itoa(res.Total))
	attachment(c, "command-history", format)
	if format == "json" {
		writeInventoryJSON(c, res)
		return
	}
	rows := make([][]string, 0, len(res.Entries)+1)
	rows = append(rows, []string{"host_id", "hostname", "user", "shell", "source_path", "line_no", "occurred_at", "first_seen_at", "last_seen_at", "command"})
	for _, e := range res.Entries {
		rows = append(rows, []string{
			e.HostID, e.Hostname, e.Username, e.Shell, e.SourcePath, strconv.FormatInt(e.LineNo, 10),
			unixRFC3339(e.OccurredAtUnix), unixRFC3339(e.FirstSeenAtUnix), unixRFC3339(e.LastSeenAtUnix), e.Command,
		})
	}
	writeCSV(c, rows)
}

func optInt(n int64) string {
	if n == 0 {
		return ""
	}
	return strconv.FormatInt(n, 10)
}

func unixRFC3339(sec int64) string {
	if sec <= 0 {
		return ""
	}
	return time.Unix(sec, 0).UTC().Format(time.RFC3339)
}

// writeCSV writes rows as text/csv. Cells that a spreadsheet would
// evaluate as a formula are prefixed with a quote: exported commands
// and values come from the hosts, not from the operator.
func writeCSV(c *gin.Context, rows [][]string) {
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Status(http.StatusOK)
	w := csv.NewWriter(c.Writer)
	for i, row := range rows {
		if i > 0 {
			csvSafeRow(row)
		}
		_ = w.Write(row)
	}
	w.Flush()
}

func csvSafeRow(row []string) {
	for i := range row {
		row[i] = csvSafe(row[i])
	}
}

func csvSafe(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

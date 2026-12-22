package api

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/operations"
)

// Host comparison routes (#473): thin adapters over compare_hosts,
// export_host_comparison and read_host_lists.

func registerInventoryCompareRoutes(g *gin.RouterGroup, h *HostsHandler) {
	g.GET("/inventory/compare", h.CompareHosts)
	g.GET("/inventory/compare/export", h.ExportHostComparison)
	g.POST("/inventory/compare/read", h.ReadHostLists)
}

func compareRequest(c *gin.Context) *operations.CompareHostsRequest {
	return &operations.CompareHostsRequest{
		Project: c.Param("pid"), HostIDs: c.QueryArray("host"), Section: c.Query("section"),
		Status: c.QueryArray("status"), Query: c.Query("q"), Row: c.Query("row"), ListPage: listPage(c),
	}
}

// CompareHosts handles GET /projects/:pid/inventory/compare.
//
// @Summary     Compare hosts side by side
// @Description One section of 2 to 10 hosts of the project, from what is stored about
// @Description them, one row per item and one cell per host. A row is different, missing
// @Description (a host is known not to have it), hidden (a value is masked, so nothing is
// @Description said about it), unknown (the data does not say) or same;
// @Description rows come in that order, then by kind, group and name. Hosts without data
// @Description are listed with collected=false and do not count. Values are cut at 4 KiB
// @Description and 20 a cell, and a page at about 4 MiB. Facts and tags need hosts:read as
// @Description well; packages, services and listeners need rpc:invoke.
// @Tags        inventory
// @Produce     json
// @Param       pid     path  string   true  "Project ID"
// @Param       host    query []string true  "Host IDs, 2 to 10 (repeatable)" collectionFormat(multi)
// @Param       section query string   true  "facts | tags | environment | processes | ssh | packages | services | listeners"
// @Param       status  query []string false "Only rows of these statuses: different | missing | hidden | unknown | same (repeatable)" collectionFormat(multi)
// @Param       q       query string   false "Substring of the row's group or name"
// @Param       row     query string   false "The key of a row whose values are cut: only that row, with whole values"
// @Param       limit   query int      false "Rows per page (default 50, max 200)"
// @Param       cursor  query string   false "next_cursor of the previous page"
// @Success     200 {object} operations.Comparison
// @Failure     400 {object} map[string]string "invalid section, status, row, limit or cursor, or not 2 to 10 hosts"
// @Failure     403 {object} map[string]string "missing inventory:read, or what the section needs"
// @Failure     404 {object} map[string]string "a host is not in the project, or is archived"
// @Failure     503 {object} map[string]string "busy with other comparisons for 10 seconds; try again"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/inventory/compare [get]
func (h *HostsHandler) CompareHosts(c *gin.Context) {
	res, err := h.ops.CompareHosts.Do(c.Request.Context(), restCaller(c), compareRequest(c))
	writeInventoryResult(c, res, err)
}

// ExportHostComparison handles GET /projects/:pid/inventory/compare/export.
//
// @Summary     Export a host comparison
// @Description The comparison as an attachment, with whole values. format=csv (default)
// @Description has a column per host; format=json has the shape of the comparison. At most
// @Description 10000 rows or about 32 MiB: X-Inventory-Truncated says whether there is more,
// @Description and X-Inventory-Next-Cursor is then the cursor to go on with. Rate limited.
// @Tags        inventory
// @Produce     json
// @Produce     text/csv
// @Param       pid     path  string   true  "Project ID"
// @Param       format  query string   false "csv (default) | json"
// @Param       host    query []string true  "Host IDs, 2 to 10 (repeatable)" collectionFormat(multi)
// @Param       section query string   true  "As for the comparison"
// @Param       status  query []string false "Only rows of these statuses (repeatable)" collectionFormat(multi)
// @Param       q       query string   false "Substring of the row's group or name"
// @Param       limit   query int      false "Max rows (default and cap 10000)"
// @Param       cursor  query string   false "X-Inventory-Next-Cursor of the previous export"
// @Success     200 {object} operations.Comparison
// @Failure     400 {object} map[string]string "as for the comparison, or a format that is not csv or json"
// @Failure     403 {object} map[string]string "missing inventory:read, or what the section needs"
// @Failure     404 {object} map[string]string "a host is not in the project, or is archived"
// @Failure     429 {object} map[string]string "rate limited"
// @Failure     503 {object} map[string]string "busy with other comparisons for 10 seconds; try again"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/inventory/compare/export [get]
func (h *HostsHandler) ExportHostComparison(c *gin.Context) {
	format, ok := exportFormat(c)
	if !ok {
		return
	}
	res, err := h.ops.ExportHostComparison.Do(c.Request.Context(), restCaller(c), compareRequest(c))
	if err != nil {
		writeInventoryError(c, err)
		return
	}
	c.Header("X-Inventory-Truncated", strconv.FormatBool(res.NextCursor != ""))
	if res.NextCursor != "" {
		c.Header("X-Inventory-Next-Cursor", res.NextCursor)
	}
	attachment(c, "compare-"+res.Section, format)
	if format == "json" {
		writeInventoryJSON(c, res)
		return
	}
	writeCSV(c, comparisonCSV(res))
}

// comparisonCSV has a column per host. The second row says when each
// host's data is from, the last ones the items.
func comparisonCSV(res *operations.Comparison) [][]string {
	head, times := []string{"kind", "group", "name", "status"}, []string{"", "", "collected_at", ""}
	for _, h := range res.Hosts {
		head = append(head, csvSafe(h.Hostname+" ("+h.HostID+")"))
		at := unixRFC3339(h.CollectedAtUnix)
		switch {
		case !h.Collected:
			at = "(no data)"
		case h.Incomplete:
			at += " (incomplete)"
		}
		times = append(times, at)
	}
	rows := make([][]string, 0, len(res.Rows)+2)
	rows = append(rows, head, times)
	for _, r := range res.Rows {
		row := []string{r.Kind, r.Group, r.Name, string(r.Status)}
		for _, cell := range r.Cells {
			row = append(row, comparisonCSVCell(cell))
		}
		rows = append(rows, row)
	}
	return rows
}

func comparisonCSVCell(cell operations.ComparedCell) string {
	switch cell.State {
	case inventory.CompareAbsent:
		return "(missing)"
	case inventory.CompareNotKnown:
		return "(not known)"
	}
	return strings.Join(cell.Values, "\n")
}

type readHostListsBody struct {
	HostIDs []string `json:"host_ids"`
	// Section is packages, services or listeners.
	Section string `json:"section"`
}

// ReadHostLists handles POST /projects/:pid/inventory/compare/read.
//
// @Summary     Read packages, services or listening ports for a comparison
// @Description Reads one of the lists that are not collected automatically from the agents
// @Description of up to 10 hosts, and stores it in place of the host's last one. Answers
// @Description with the outcome of each host: one that is offline, lacks the plugin or has
// @Description collection disabled by its policy keeps what was stored. Rate limited.
// @Tags        inventory
// @Accept      json
// @Produce     json
// @Param       pid  path string            true "Project ID"
// @Param       body body readHostListsBody true "Hosts and section"
// @Success     200 {object} operations.HostListsRead
// @Failure     400 {object} map[string]string "invalid body or section, or more than 10 hosts"
// @Failure     403 {object} map[string]string "missing rpc:invoke"
// @Failure     404 {object} map[string]string "a host is not in the project, or is archived"
// @Failure     429 {object} map[string]string "rate limited"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/inventory/compare/read [post]
func (h *HostsHandler) ReadHostLists(c *gin.Context) {
	var body readHostListsBody
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid body: " + err.Error()})
		return
	}
	res, err := h.ops.ReadHostLists.Do(c.Request.Context(), restCaller(c), &operations.ReadHostListsRequest{
		Project: c.Param("pid"), HostIDs: body.HostIDs, Section: body.Section,
	})
	writeInventoryResult(c, res, err)
}

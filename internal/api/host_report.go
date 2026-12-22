package api

import (
	"bytes"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/hostreport"
	"github.com/WangYihang/Platypus/internal/operations"
)

// Host report routes (#471): thin adapters over get_host_report_contents
// and export_host_report.

func registerHostReportRoutes(g *gin.RouterGroup, h *HostsHandler) {
	g.GET("/hosts/:hid/report", h.ExportHostReport)
	g.GET("/hosts/:hid/report/contents", h.GetHostReportContents)
}

// GetHostReportContents handles GET /projects/:pid/hosts/:hid/report/contents.
//
// @Summary     What a report on the host would have
// @Description The sections of a report, in its order: whether the caller may have it,
// @Description whether there is data, when it was collected and what is missing.
// @Tags        inventory
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Success     200 {object} operations.HostReportContents
// @Failure     403 {object} map[string]string "missing hosts:read"
// @Failure     404 {object} map[string]string
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/report/contents [get]
func (h *HostsHandler) GetHostReportContents(c *gin.Context) {
	res, err := h.ops.HostReportContents.Do(c.Request.Context(), restCaller(c),
		&operations.HostReportContentsRequest{HostTarget: restHostTarget(c)})
	writeInventoryResult(c, res, err)
}

// ExportHostReport handles GET /projects/:pid/hosts/:hid/report.
//
// @Summary     Make a report on a host
// @Description One document with what the server has stored about the host, downloaded as
// @Description an attachment: an HTML file that needs nothing else, or its data as JSON.
// @Description Nothing is read from the agent, so it works for an offline host. Each section
// @Description needs the permission of its view; one the caller may not see, left out or has
// @Description no data is still named. Long lists are cut, with their total and order.
// @Description Commands are only in it with commands=true, masked as in the caller's views;
// @Description values of environment variables never are. Recorded in the activity log. Rate
// @Description limited.
// @Tags        inventory
// @Produce     json
// @Produce     html
// @Param       pid      path  string   true  "Project ID"
// @Param       hid      path  string   true  "Host ID"
// @Param       format   query string   false "html (default) | json"
// @Param       section  query []string false "Only these sections (repeatable): findings | alerts | config | ssh | logins | autostart | environment | history | processes | listeners | services | packages" collectionFormat(multi)
// @Param       commands query bool     false "Include commands"
// @Success     200 {object} operations.HostReport
// @Failure     400 {object} map[string]string "unknown format or section"
// @Failure     403 {object} map[string]string "missing hosts:read"
// @Failure     404 {object} map[string]string
// @Failure     429 {object} map[string]string "rate limited"
// @Failure     503 {object} map[string]string "busy with other reports for 10 seconds; try again"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/report [get]
func (h *HostsHandler) ExportHostReport(c *gin.Context) {
	format := c.DefaultQuery("format", "html")
	if format != "html" && format != "json" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "format must be html or json"})
		return
	}
	res, err := h.ops.ExportHostReport.Do(c.Request.Context(), restCaller(c), &operations.HostReportRequest{
		HostTarget: restHostTarget(c), Sections: c.QueryArray("section"), Commands: queryBool(c, "commands"), Format: format,
	})
	if err != nil {
		writeInventoryError(c, err)
		return
	}
	var page bytes.Buffer
	if format == "html" {
		if err := hostreport.WriteHTML(&page, res); err != nil {
			writeInventoryError(c, err)
			return
		}
	}
	attachmentNamed(c, "report-"+plainFilename(res.Host.Hostname), format)
	if format == "json" {
		writeInventoryJSON(c, res)
		return
	}
	writeInventoryBody(c, "text/html; charset=utf-8", page.Bytes())
}

// plainFilename keeps of a host's name what is safe in any file name.
func plainFilename(name string) string {
	safe := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '.', r == '_':
			return r
		}
		return '_'
	}, name)
	return strings.Trim(safe[:min(len(safe), 64)], ".")
}

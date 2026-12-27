package api

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/codec/json"

	"github.com/WangYihang/Platypus/internal/hostreport"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/translate"
)

// Host report routes: thin adapters over the host report operations.

func registerHostReportRoutes(g *gin.RouterGroup, h *HostsHandler) {
	g.GET("/hosts/:hid/report/contents", h.GetHostReportContents)
	g.POST("/hosts/:hid/reports", h.CreateHostReport)
	g.GET("/hosts/:hid/reports", h.ListHostReports)
	g.GET("/hosts/:hid/reports/:rid", h.GetHostReport)
	g.DELETE("/hosts/:hid/reports/:rid", h.DeleteHostReport)
}

// GetHostReportContents handles GET /projects/:pid/hosts/:hid/report/contents.
//
// @Summary     What a report on the host would have
// @Description The sections of a report, in its order: whether the caller may have it,
// @Description whether there is data, when it was collected and what is missing.
// @ID          get_host_report_contents
// @x-web-ui    true
// @Tags        inventory
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Success     200 {object} operations.HostReportContents
// @Failure     403 {object} deniedJSON "missing hosts:read"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/report/contents [get]
func (h *HostsHandler) GetHostReportContents(c *gin.Context) {
	res, err := h.ops.HostReportContents.Do(c.Request.Context(), restCaller(c),
		&operations.HostReportContentsRequest{HostTarget: restHostTarget(c)})
	writeInventoryResult(c, res, err)
}

// CreateHostReport handles POST /projects/:pid/hosts/:hid/reports.
//
// @Summary     Make a report on a host
// @Description Answers at once with a bulk task of kind host_report, which makes one document with what
// @Description the server has stored about the host. The report has the id of the task and is there once
// @Description the task succeeded. One is made at a time; others wait. It is made with the permissions
// @Description that the caller has then. With an id chosen by the caller, a repeated request answers
// @Description with the same task. Nothing is read from the agent, so it works for an
// @Description offline or archived host. Each section needs the permission of its view; one the
// @Description caller may not see, left out or has no data is still named. Long lists are cut,
// @Description with their total and order. Commands and values of environment variables are only
// @Description in it when asked for; secrets in them are masked by pattern, whatever the host's
// @Description policy. A report never changes. Recorded in the activity log. Rate limited.
// @ID          create_host_report
// @Tags        inventory
// @Accept      json
// @Produce     json
// @Param       pid  path string true  "Project ID"
// @Param       hid  path string true  "Host ID"
// @Param       body body operations.CreateHostReportRequest false "Sections (all if empty: findings, alerts, config, ssh, logins, autostart, containers, environment, history, processes, listeners, services, packages) and options"
// @Success     202 {object} operations.BulkTaskView
// @Failure     400 {object} errorJSON "unknown section, or id is not a UUID"
// @Failure     403 {object} deniedJSON "missing hosts:read, or inventory:secrets for values"
// @Failure     404 {object} errorJSON
// @Failure     409 {object} errorJSON "the id was used for something else"
// @Failure     429 {object} errorJSON "rate limited"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/reports [post]
func (h *HostsHandler) CreateHostReport(c *gin.Context) {
	var req operations.CreateHostReportRequest
	if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
		badRequest(c, "invalid body")
		return
	}
	req.HostTarget = restHostTarget(c)
	res, err := h.ops.CreateHostReport.Do(c.Request.Context(), restCaller(c), &req)
	writeOpResult(c, http.StatusAccepted, res, err)
}

// ListHostReports handles GET /projects/:pid/hosts/:hid/reports.
//
// @Summary     List a host's reports
// @Description The stored reports, the newest first, without their data.
// @ID          list_host_reports
// @Tags        inventory
// @Produce     json
// @Param       pid    path  string true  "Project ID"
// @Param       hid    path  string true  "Host ID"
// @Param       limit  query int    false "Page size (default 50, max 200)"
// @Param       cursor query string false "next_cursor of the previous page"
// @Success     200 {object} operations.HostReportsPage
// @Failure     400 {object} errorJSON
// @Failure     403 {object} deniedJSON "missing hosts:read"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/reports [get]
func (h *HostsHandler) ListHostReports(c *gin.Context) {
	res, err := h.ops.ListHostReports.Do(c.Request.Context(), restCaller(c),
		&operations.ListHostReportsRequest{HostTarget: restHostTarget(c), ListPage: listPage(c)})
	writeInventoryResult(c, res, err)
}

// GetHostReport handles GET /projects/:pid/hosts/:hid/reports/:rid.
//
// @Summary     Read a report on a host
// @Description The report as a PDF or an HTML file that needs nothing else, or its data as JSON. All
// @Description are made when they are asked for. A section needs the permission of its view now, whoever
// @Description made the report, and inventory:secrets if it has commands or values that only those may
// @Description see; one that is missing is named as not permitted. Recorded in the activity log.
// @ID          get_host_report
// @Tags        inventory
// @Produce     json
// @Produce     html
// @Produce     application/pdf
// @Param       pid      path  string true  "Project ID"
// @Param       hid      path  string true  "Host ID"
// @Param       rid      path  string true  "Report ID"
// @Param       format   query string false "html (default) | pdf | json"
// @Param       lang     query string false "Language of a PDF or HTML file: en-US (default) | zh-CN. JSON is always as stored"
// @Param       download query bool   false "It is saved, not looked at: for the activity log"
// @Success     200 {object} operations.HostReport
// @Failure     400 {object} errorJSON "unknown format or language"
// @Failure     403 {object} deniedJSON "missing hosts:read"
// @Failure     404 {object} errorJSON
// @Failure     503 {object} errorJSON "busy with other reports for 10 seconds; try again"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/reports/{rid} [get]
func (h *HostsHandler) GetHostReport(c *gin.Context) {
	format := c.DefaultQuery("format", "html")
	if !slices.Contains([]string{"html", "pdf", "json"}, format) {
		badRequest(c, "format must be html, pdf or json")
		return
	}
	lang, ok := translate.Parse(c.Query("lang"))
	if !ok {
		badRequest(c, "lang must be en-US or zh-CN")
		return
	}
	var file bytes.Buffer
	contentType := "application/json; charset=utf-8"
	res, err := h.ops.GetHostReport.Do(c.Request.Context(), restCaller(c), &operations.StoredHostReportRequest{
		HostTarget: restHostTarget(c), ID: c.Param("rid"), Download: queryBool(c, "download"), Format: format,
		Render: func(r *operations.HostReport) error {
			switch format {
			case "pdf":
				contentType = "application/pdf"
				return hostreport.WritePDF(&file, r, hostreport.Language(lang))
			case "html":
				contentType = "text/html; charset=utf-8"
				return hostreport.WriteHTML(&file, r, hostreport.Language(lang))
			}
			return json.API.NewEncoder(&file).Encode(r)
		},
	})
	if err != nil {
		writeError(c, err)
		return
	}
	// Always an attachment, so that it never runs as a page of the server.
	attachmentNamed(c, "report-"+plainFilename(res.Host.Hostname), format, time.Unix(res.GeneratedAtUnix, 0))
	if format != "json" {
		// Should a browser show it all the same, then without scripts and requests.
		c.Header("Content-Security-Policy", hostreport.ContentSecurityPolicy+"; sandbox; frame-ancestors 'none'")
	}
	writeInventoryBody(c, contentType, file.Bytes())
}

// DeleteHostReport handles DELETE /projects/:pid/hosts/:hid/reports/:rid.
//
// @Summary     Delete a report on a host
// @Description For who made it, and for hosts:manage. Recorded in the activity log.
// @ID          delete_host_report
// @Tags        inventory
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Param       rid path string true "Report ID"
// @Success     204 "deleted"
// @Failure     403 {object} deniedJSON "someone else made it, and hosts:manage is missing"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/reports/{rid} [delete]
func (h *HostsHandler) DeleteHostReport(c *gin.Context) {
	if _, err := h.ops.DeleteHostReport.Do(c.Request.Context(), restCaller(c),
		&operations.StoredHostReportRequest{HostTarget: restHostTarget(c), ID: c.Param("rid")}); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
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

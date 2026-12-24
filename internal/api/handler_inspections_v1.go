package api

import (
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
)

// InspectionsNotifyEvent is the /notify event type pushed when a project's
// inspections changed or a run of one began or ended.
const InspectionsNotifyEvent = "inspections_changed"

// InspectionsNotifier publishes InspectionsNotifyEvent
// (inspections.Runner.OnChange and operations.Hooks.InspectionsChanged).
func InspectionsNotifier(hub NotifyPublisher) func(projectID string) {
	return func(projectID string) {
		hub.Publish(ProjectScope(projectID), InspectionsNotifyEvent, map[string]string{"project_id": projectID})
	}
}

// RegisterV1InspectionRoutes mounts the inspections and their runs.
// The routes only authenticate; the operations authorize.
func RegisterV1InspectionRoutes(engine *gin.Engine, db *storage.DB, rbac *RBAC, changed func(projectID string)) {
	ops := operations.New(operations.Deps{DB: db, Hooks: operations.Hooks{InspectionsChanged: changed}})
	g := engine.Group("/api/v1/projects/:pid", rbac.RequireAuth())
	g.GET("/inspections", listInspections(ops))
	g.POST("/inspections", createInspection(ops))
	g.PATCH("/inspections/:id", updateInspection(ops))
	g.DELETE("/inspections/:id", deleteInspection(ops))
	g.POST("/inspections/:id/run", runInspection(ops))
	g.GET("/inspections/:id/runs", listInspectionRuns(ops))
	g.GET("/inspection_runs/:id", getInspectionRun(ops))
	g.GET("/inspection_runs/:id/results", listInspectionResults(ops))
	g.GET("/inspection_runs/:id/results/export", exportInspectionResults(ops))
}

func inspectionRequest(c *gin.Context) operations.InspectionRequest {
	return operations.InspectionRequest{Project: c.Param("pid"), ID: c.Param("id")}
}

// listInspections lists a project's inspections.
//
// @Summary     List inspections
// @Description The oldest first, each with its latest run. A run leaves out the checks whose
// @Description source the caller may not read (hidden_checks).
// @ID          list_inspections
// @Tags        inspections
// @Produce     json
// @Param       pid    path  string true  "Project ID"
// @Param       limit  query int    false "page size (default 50, max 200)"
// @Param       cursor query string false "next_cursor of the previous page"
// @Success     200 {object} operations.InspectionsPage
// @Failure     400 {object} errorJSON "bad limit or cursor"
// @Failure     403 {object} deniedJSON
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/inspections [get]
func listInspections(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		res, err := ops.ListInspections.Do(c.Request.Context(), restCaller(c), &operations.ListInspectionsRequest{Project: c.Param("pid"), ListPage: listPage(c)})
		writeOpResult(c, http.StatusOK, res, err)
	}
}

// createInspection adds an inspection.
//
// @Summary     Create an inspection
// @Description The checks are ssh_logins, ssh_keys, ssh_server, sudo, persistence, containers,
// @Description credential_files, exposed_services, certificates, allowed_ports, disk, hardware, updates, package_sources
// @Description and changed_files. Each takes max_age_hours (48, changed_files 720): older data does not count as passed. Those on findings
// @Description take severity (medium), allowed_ports takes ports, disk takes percent (90).
// @Description Needs alerts:manage, and for each check the permission to read its source.
// @ID          create_inspection
// @Tags        inspections
// @Accept      json
// @Produce     json
// @Param       pid  path string                      true "Project ID"
// @Param       body body operations.InspectionFields true "name and checks are required"
// @Success     201 {object} operations.InspectionView
// @Failure     400 {object} errorJSON "bad name, check, parameter or scope"
// @Failure     403 {object} deniedJSON
// @Failure     404 {object} errorJSON "no such project"
// @Failure     409 {object} errorJSON "the project has as many as it may"
// @Security    BearerAuth
// @x-example   {"name": "Access", "checks": [{"check": "sudo", "severity": "medium"}, {"check": "disk", "percent": 90}], "scope": {"tag": "env=prod"}, "schedule": {"every": "day", "at": "06:00", "time_zone": "Europe/Berlin"}}
// @Router      /api/v1/projects/{pid}/inspections [post]
func createInspection(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		var body operations.InspectionFields
		if err := c.ShouldBindJSON(&body); err != nil {
			badRequest(c, "invalid json: %v", err)
			return
		}
		res, err := ops.CreateInspection.Do(c.Request.Context(), restCaller(c), &operations.CreateInspectionRequest{Project: c.Param("pid"), InspectionFields: body})
		writeOpResult(c, http.StatusCreated, res, err)
	}
}

// updateInspection changes an inspection.
//
// @Summary     Change an inspection
// @Description Absent fields stay; checks and scope are replaced as a whole. Earlier runs keep
// @Description the checks and hosts they had. Needs alerts:manage.
// @ID          update_inspection
// @Tags        inspections
// @Accept      json
// @Produce     json
// @Param       pid  path string                      true "Project ID"
// @Param       id   path string                      true "Inspection ID"
// @Param       body body operations.InspectionFields true "what to change"
// @Success     200 {object} operations.InspectionView
// @Failure     400 {object} errorJSON "bad name, check, parameter or scope, or nothing to change"
// @Failure     403 {object} deniedJSON
// @Failure     404 {object} errorJSON "no such inspection"
// @Security    BearerAuth
// @x-example   {"name": "Access", "only_new_failures": true}
// @Router      /api/v1/projects/{pid}/inspections/{id} [patch]
func updateInspection(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		var body operations.InspectionFields
		if err := c.ShouldBindJSON(&body); err != nil {
			badRequest(c, "invalid json: %v", err)
			return
		}
		res, err := ops.UpdateInspection.Do(c.Request.Context(), restCaller(c), &operations.UpdateInspectionRequest{InspectionRequest: inspectionRequest(c), InspectionFields: body})
		writeOpResult(c, http.StatusOK, res, err)
	}
}

// deleteInspection deletes an inspection.
//
// @Summary     Delete an inspection
// @Description Its runs and their results are deleted too. Needs alerts:manage.
// @ID          delete_inspection
// @Tags        inspections
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       id  path string true "Inspection ID"
// @Success     200 {object} operations.DeletedInspection
// @Failure     403 {object} deniedJSON
// @Failure     404 {object} errorJSON "no such inspection"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/inspections/{id} [delete]
func deleteInspection(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		req := inspectionRequest(c)
		res, err := ops.DeleteInspection.Do(c.Request.Context(), restCaller(c), &req)
		writeOpResult(c, http.StatusOK, res, err)
	}
}

// runInspection starts a run.
//
// @Summary     Run an inspection
// @Description Judges the data stored for the hosts in scope, also of offline ones; nothing is
// @Description collected and no host is asked. The answer is the run, which goes on by itself.
// @Description Needs hosts:scan.
// @ID          run_inspection
// @Tags        inspections
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       id  path string true "Inspection ID"
// @Success     202 {object} operations.InspectionRunView
// @Failure     403 {object} deniedJSON
// @Failure     404 {object} errorJSON "no such inspection"
// @Failure     409 {object} errorJSON "it is running already"
// @Failure     429 {object} errorJSON "rate limited"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/inspections/{id}/run [post]
func runInspection(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		req := inspectionRequest(c)
		res, err := ops.RunInspection.Do(c.Request.Context(), restCaller(c), &req)
		writeOpResult(c, http.StatusAccepted, res, err)
	}
}

// listInspectionRuns lists the runs of an inspection.
//
// @Summary     List the runs of an inspection
// @Description The latest first, with the number of hosts by result for each check.
// @ID          list_inspection_runs
// @Tags        inspections
// @Produce     json
// @Param       pid    path  string true  "Project ID"
// @Param       id     path  string true  "Inspection ID"
// @Param       limit  query int    false "page size (default 50, max 200)"
// @Param       cursor query string false "next_cursor of the previous page"
// @Success     200 {object} operations.InspectionRunsPage
// @Failure     400 {object} errorJSON "bad limit or cursor"
// @Failure     403 {object} deniedJSON
// @Failure     404 {object} errorJSON "no such inspection"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/inspections/{id}/runs [get]
func listInspectionRuns(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		res, err := ops.ListInspectionRuns.Do(c.Request.Context(), restCaller(c), &operations.ListInspectionRunsRequest{
			Project: c.Param("pid"), InspectionID: c.Param("id"), ListPage: listPage(c),
		})
		writeOpResult(c, http.StatusOK, res, err)
	}
}

// getInspectionRun returns one run.
//
// @Summary     Get a run of an inspection
// @Description Also names the checks and hosts that the run before had and this one has not.
// @ID          get_inspection_run
// @Tags        inspections
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       id  path string true "Run ID"
// @Success     200 {object} operations.InspectionRunDetail
// @Failure     403 {object} deniedJSON
// @Failure     404 {object} errorJSON "no such run"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/inspection_runs/{id} [get]
func getInspectionRun(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		res, err := ops.GetInspectionRun.Do(c.Request.Context(), restCaller(c), &operations.InspectionRunRequest{Project: c.Param("pid"), ID: c.Param("id")})
		writeOpResult(c, http.StatusOK, res, err)
	}
}

func inspectionResultsRequest(c *gin.Context) *operations.InspectionResultsRequest {
	return &operations.InspectionResultsRequest{
		Project: c.Param("pid"), ID: c.Param("id"),
		Result: c.Query("result"), Check: c.Query("check"), Change: c.Query("change"), HostID: c.Query("host_id"), Query: c.Query("q"),
		ListPage: listPage(c),
	}
}

// listInspectionResults lists what a run found.
//
// @Summary     List the results of a run
// @Description One per host and check, by the name of the host. unknown means that the stored
// @Description data does not say. change compares with the run before. Checks whose source the
// @Description caller may not read are left out (hidden_checks).
// @ID          list_inspection_results
// @Tags        inspections
// @Produce     json
// @Param       pid     path  string true  "Project ID"
// @Param       id      path  string true  "Run ID"
// @Param       result  query string false "only these results, separated by commas: failed, warning, unknown, passed, not_applicable"
// @Param       check   query string false "only these checks, separated by commas"
// @Param       change  query string false "only these changes, separated by commas: newly_failed, still_failing, fixed, no_longer_known, first"
// @Param       host_id query string false "only this host"
// @Param       q       query string false "only hosts whose name contains this"
// @Param       limit   query int    false "page size (default 50, max 200)"
// @Param       cursor  query string false "next_cursor of the previous page"
// @Success     200 {object} operations.InspectionResultsPage
// @Failure     400 {object} errorJSON "bad filter, limit or cursor"
// @Failure     403 {object} deniedJSON
// @Failure     404 {object} errorJSON "no such run"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/inspection_runs/{id}/results [get]
func listInspectionResults(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		res, err := ops.ListInspectionResults.Do(c.Request.Context(), restCaller(c), inspectionResultsRequest(c))
		writeOpResult(c, http.StatusOK, res, err)
	}
}

// exportInspectionResults downloads what a run found.
//
// @Summary     Export the results of a run
// @Description All that match, as CSV. X-Hidden-Checks says how many checks are left out,
// @Description because the caller may not read their source. An entry of the activity log.
// @Description Rate limited.
// @ID          export_inspection_results
// @Tags        inspections
// @Produce     text/csv,json
// @Param       pid     path  string true  "Project ID"
// @Param       id      path  string true  "Run ID"
// @Param       result  query string false "only these results, separated by commas: failed, warning, unknown, passed, not_applicable"
// @Param       check   query string false "only these checks, separated by commas"
// @Param       change  query string false "only these changes, separated by commas: newly_failed, still_failing, fixed, no_longer_known, first"
// @Param       host_id query string false "only this host"
// @Param       q       query string false "only hosts whose name contains this"
// @Success     200 {file} file
// @Failure     400 {object} errorJSON "bad filter"
// @Failure     403 {object} deniedJSON
// @Failure     404 {object} errorJSON "no such run"
// @Failure     429 {object} errorJSON "rate limited"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/inspection_runs/{id}/results/export [get]
func exportInspectionResults(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		exp, err := ops.ExportInspectionResults.Do(c.Request.Context(), restCaller(c), inspectionResultsRequest(c))
		if err != nil {
			writeError(c, err)
			return
		}
		attachmentNamed(c, "inspection-"+exp.RunID, "csv", time.UnixMilli(exp.StartedAtMs))
		c.Header("Content-Type", "text/csv; charset=utf-8")
		c.Header("X-Hidden-Checks", strconv.Itoa(exp.HiddenChecks))
		writeInspectionCSV(c, exp)
	}
}

func writeInspectionCSV(c *gin.Context, exp *operations.InspectionExport) {
	w := newCSVWriter(c.Writer)
	defer w.Flush()
	_ = w.Write([]string{"host_id", "hostname", "check", "result", "previous", "change", "reason", "collected_at", "findings_total", "severity", "finding_id", "finding"})
	for {
		page, err := exp.Next(c.Request.Context())
		if err != nil {
			w.Flush()
			_, _ = fmt.Fprintf(c.Writer, "\n# error: %s\n", err.Error())
			return
		}
		if page == nil {
			return
		}
		for i := range page {
			for _, row := range inspectionCSVRows(&page[i]) {
				if err := w.Write(row); err != nil {
					return
				}
			}
		}
	}
}

// inspectionCSVRows is a row for each finding of r that was kept, at least
// one.
func inspectionCSVRows(r *operations.InspectionResultView) [][]string {
	findings, collected := r.Findings, ""
	if len(findings) == 0 {
		findings = []storage.InspectionFinding{{}}
	}
	if r.CollectedAtMs > 0 {
		collected = time.UnixMilli(r.CollectedAtMs).UTC().Format(time.RFC3339)
	}
	rows := make([][]string, len(findings))
	for i, f := range findings {
		rows[i] = []string{
			r.HostID, r.Hostname, r.Check, r.Result, r.Previous, r.Change, r.Reason, collected,
			strconv.Itoa(r.FindingsTotal), f.Severity, f.ID, f.Title,
		}
	}
	return rows
}

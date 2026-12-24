package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
)

// Routes of what is broken on the hosts: thin adapters over
// the operations of ops_problems.go.

func registerProblemsRoutes(g *gin.RouterGroup, h *HostsHandler) {
	g.GET("/problems", h.ListProblems)
	g.PUT("/problems/expected", h.ExpectProblem)
	g.DELETE("/problems/expected", h.UnexpectProblem)
}

// ListProblems handles GET /projects/:pid/problems.
//
// @Summary     What is broken on a project's hosts
// @Description One page of the problems that the last collections found, one for each thing and what
// @Description is wrong with it, the worst first: a RAID without a disk, for example. coverage says
// @Description of how many hosts nothing is known, which does not mean that they are well. Security
// @Description findings are not here. Needs inventory:read.
// @ID          list_problems
// @Tags        inventory
// @Produce     json
// @Param       pid      path  string true  "Project ID"
// @Param       host_id  query string false "Only those of this host"
// @Param       kind     query []string false "hardware | services | backups; may be repeated" collectionFormat(multi)
// @Param       severity query []string false "critical | high | medium | low | info; may be repeated" collectionFormat(multi)
// @Param       tag      query string false "Only hosts with this tag: a key, or key=value"
// @Param       q        query string false "Part of the thing, the title, the detail or the host's name"
// @Param       problem  query []string false "Only with q, at most 100: kind and problem, such as hardware.raid_degraded, that match as well as the text; may be repeated" collectionFormat(multi)
// @Param       expected query bool   false "Also those that somebody marked as expected"
// @Param       sort     query string false "severity (default) | since"
// @Param       desc     query bool   false "Largest first, with sort"
// @Param       limit    query int    false "Problems per page (default 50, max 200)"
// @Param       cursor   query string false "next_cursor of the previous page"
// @Success     200 {object} operations.Problems
// @Failure     400 {object} errorJSON "invalid kind, severity, sort, limit or cursor, or too many problems"
// @Failure     403 {object} deniedJSON "missing inventory:read"
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/problems [get]
func (h *HostsHandler) ListProblems(c *gin.Context) {
	res, err := h.ops.ListProblems.Do(c.Request.Context(), restCaller(c), &operations.ProblemsRequest{
		Project: c.Param("pid"), HostID: c.Query("host_id"), Kinds: c.QueryArray("kind"), Severities: c.QueryArray("severity"),
		Tag: c.Query("tag"), Query: c.Query("q"), OrProblems: c.QueryArray("problem"), Expected: c.Query("expected") == "true", SortBy: sortBy(c), ListPage: listPage(c),
	})
	writeInventoryResult(c, res, err)
}

// ExpectProblem handles PUT /projects/:pid/problems/expected.
//
// @Summary     Mark a problem as expected
// @Description Says that somebody knows of a problem that is there now, on one host or, without
// @Description host_id, on every host of the project. It opens no alert then, ends an open one, and
// @Description is listed only on request. When the problem gets more severe the mark no longer
// @Description covers it. Needs inventory:accept.
// @ID          expect_problem
// @Tags        inventory
// @Accept      json
// @Param       pid  path string true "Project ID"
// @Param       body body operations.ExpectProblemRequest true "Problem and why it is expected"
// @Success     204
// @Failure     400 {object} errorJSON
// @Failure     403 {object} deniedJSON "missing inventory:accept"
// @Failure     404 {object} errorJSON "there is no such problem now"
// @Security    BearerAuth
// @x-example   {"kind": "hardware", "item": "sda", "problem": "disk_failing", "note": "The disk is replaced on Friday."}
// @Router      /api/v1/projects/{pid}/problems/expected [put]
func (h *HostsHandler) ExpectProblem(c *gin.Context) {
	var req operations.ExpectProblemRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequest(c, "invalid body: %s", err)
		return
	}
	req.Project = c.Param("pid")
	if _, err := h.ops.ExpectProblem.Do(c.Request.Context(), restCaller(c), &req); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// UnexpectProblem handles DELETE /projects/:pid/problems/expected.
//
// @Summary     Take back that a problem is expected
// @Description Removes a mark. If the problem is still there, it opens an alert. host_id is that of
// @Description the mark: without it, the mark for every host of the project. Needs
// @Description inventory:accept.
// @ID          unexpect_problem
// @Tags        inventory
// @Param       pid     path  string true  "Project ID"
// @Param       host_id query string false "Host of the mark"
// @Param       kind    query string true  "Kind of the problem" example(hardware)
// @Param       item    query string true  "Thing it is about" example(sda)
// @Param       problem query string true  "What is wrong with it" example(disk_failing)
// @Success     204
// @Failure     400 {object} errorJSON
// @Failure     403 {object} deniedJSON "missing inventory:accept"
// @Failure     404 {object} errorJSON "it is not marked"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/problems/expected [delete]
func (h *HostsHandler) UnexpectProblem(c *gin.Context) {
	if _, err := h.ops.UnexpectProblem.Do(c.Request.Context(), restCaller(c), &operations.UnexpectProblemRequest{
		Project: c.Param("pid"),
		HostID:  c.Query("host_id"), Kind: c.Query("kind"), Item: c.Query("item"), Problem: c.Query("problem"),
	}); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

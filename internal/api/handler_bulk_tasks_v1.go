package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
)

// BulkTaskNotifyEvent is the /notify event type pushed when a bulk task
// changed: created, a host's state, cancelled, finished. It names the
// task only; a client reads the task again.
const BulkTaskNotifyEvent = "bulk_task_updated"

// BulkTaskNotifier publishes BulkTaskNotifyEvent
// (operations.BulkTasks.Notify).
func BulkTaskNotifier(hub NotifyPublisher) func(projectID, taskID, kind string) {
	return func(projectID, taskID, kind string) {
		hub.Publish(ProjectScope(projectID), BulkTaskNotifyEvent, map[string]string{
			"project_id": projectID, "task_id": taskID, "kind": kind,
		})
	}
}

// BulkTasksResponse is one page of a project's bulk tasks.
type BulkTasksResponse struct {
	Tasks      []operations.BulkTaskView `json:"tasks"`
	NextCursor string                    `json:"next_cursor,omitempty"`
}

// BulkTaskHostsResponse is one page of a bulk task's hosts.
type BulkTaskHostsResponse struct {
	Hosts      []operations.BulkTaskHostView `json:"hosts"`
	NextCursor string                        `json:"next_cursor,omitempty"`
}

// BulkTaskHostResponse is one host of a bulk task with its answer.
type BulkTaskHostResponse struct {
	operations.BulkTaskHostView
	// Result is what the host answered, in the shape of a bulk exec
	// row; absent for other kinds and for a host that did not run the
	// command.
	Result *BulkExecResult `json:"result,omitempty"`
}

// BulkTaskRetryRequest is the body of a retry; it may be empty.
type BulkTaskRetryRequest struct {
	// States are the host states to repeat: failed, offline, unknown,
	// cancelled. Default: failed and offline.
	States []string `json:"states,omitempty"`
	// Codes, when given, are the codes a host must have one of, such as
	// busy.
	Codes []string `json:"codes,omitempty"`
}

// registerV1BulkTaskRoutes mounts the stored bulk tasks (#533). The
// routes only authenticate; the operations ask for the permission of
// what each task does.
func registerV1BulkTaskRoutes(engine *gin.Engine, ops *operations.Service, rbac *RBAC) {
	g := engine.Group("/api/v1/projects/:pid/bulk_tasks", rbac.RequireAuth())
	g.GET("", listBulkTasks(ops))
	g.GET("/:id", getBulkTask(ops))
	g.GET("/:id/hosts", listBulkTaskHosts(ops))
	g.GET("/:id/hosts/:seq", getBulkTaskHost(ops))
	g.POST("/:id/cancel", cancelBulkTask(ops))
	g.POST("/:id/retry", retryBulkTask(ops))
}

func bulkTaskTarget(c *gin.Context) operations.BulkTaskRequest {
	return operations.BulkTaskRequest{Project: c.Param("pid"), ID: c.Param("id")}
}

// writeOpResult answers with body, or with err as JSON.
func writeOpResult(c *gin.Context, status int, body any, err error) {
	if err != nil {
		writeOpJSONError(c, err)
		return
	}
	c.JSON(status, body)
}

// listBulkTasks lists a project's bulk tasks.
//
// @Summary     List bulk tasks
// @Description Newest first. Lists only the kinds of task the caller may run
// @Description (exec needs hosts:exec, agent_upgrade hosts:upgrade); others are left out.
// @Tags        bulk-tasks
// @Produce     json
// @Param       pid    path  string true  "Project ID"
// @Param       kind   query string false "one kind only: exec or agent_upgrade"
// @Param       active query bool   false "unfinished tasks only"
// @Param       limit  query int    false "page size (default 50, max 200)"
// @Param       cursor query string false "next_cursor of the previous page"
// @Success     200 {object} BulkTasksResponse
// @Failure     400 {object} map[string]string "bad kind, active, limit or cursor"
// @Failure     403 {object} map[string]string
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/bulk_tasks [get]
func listBulkTasks(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		res, err := ops.ListBulkTasks.Do(c.Request.Context(), restCaller(c), &operations.ListBulkTasksRequest{
			Project: c.Param("pid"), Kind: c.Query("kind"), Active: c.Query("active"), ListPage: listPage(c),
		})
		if err != nil {
			writeOpJSONError(c, err)
			return
		}
		c.JSON(http.StatusOK, BulkTasksResponse{Tasks: res.Tasks, NextCursor: res.NextCursor})
	}
}

// getBulkTask returns one bulk task.
//
// @Summary     Get a bulk task
// @Description With its counts per host state and code, and what was asked for: for a
// @Description command, the command, args, cwd, timeout_ms and the names of its
// @Description environment variables (never their values); for an agent upgrade, the
// @Description target.
// @Tags        bulk-tasks
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       id  path string true "Bulk task ID"
// @Success     200 {object} operations.BulkTaskView
// @Failure     403 {object} map[string]string
// @Failure     404 {object} map[string]string
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/bulk_tasks/{id} [get]
func getBulkTask(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		req := bulkTaskTarget(c)
		res, err := ops.GetBulkTask.Do(c.Request.Context(), restCaller(c), &req)
		writeOpResult(c, http.StatusOK, res, err)
	}
}

// listBulkTaskHosts lists the hosts of a bulk task.
//
// @Summary     List a bulk task's hosts
// @Description In request order. A command's output is left out; an agent upgrade has
// @Description its progress (upgrade).
// @Description Host states: queued, running, succeeded, failed, offline (nothing was
// @Description sent), cancelled (nothing was sent), unknown (the server stopped or lost
// @Description the agent after it may have sent the request, which may have taken effect).
// @Tags        bulk-tasks
// @Produce     json
// @Param       pid    path  string true  "Project ID"
// @Param       id     path  string true  "Bulk task ID"
// @Param       state  query string false "only these states, separated by commas"
// @Param       code   query string false "only these codes, separated by commas"
// @Param       limit  query int    false "page size (default 50, max 200)"
// @Param       cursor query string false "next_cursor of the previous page"
// @Success     200 {object} BulkTaskHostsResponse
// @Failure     400 {object} map[string]string "bad state, limit or cursor"
// @Failure     403 {object} map[string]string
// @Failure     404 {object} map[string]string
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/bulk_tasks/{id}/hosts [get]
func listBulkTaskHosts(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		res, err := ops.ListBulkTaskHosts.Do(c.Request.Context(), restCaller(c), &operations.ListBulkTaskHostsRequest{
			BulkTaskRequest: bulkTaskTarget(c), State: c.Query("state"), Code: c.Query("code"), ListPage: listPage(c),
		})
		if err != nil {
			writeOpJSONError(c, err)
			return
		}
		c.JSON(http.StatusOK, BulkTaskHostsResponse{Hosts: res.Hosts, NextCursor: res.NextCursor})
	}
}

// getBulkTaskHost returns one host of a bulk task with its answer.
//
// @Summary     Get one host of a bulk task
// @Description As in the list. A command adds result, the row a bulk exec call returns
// @Description for the host: exit_code,
// @Description and stdout and stderr (base64, each cut to 16 KiB), as the host sent
// @Description them, unmasked.
// @Tags        bulk-tasks
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       id  path string true "Bulk task ID"
// @Param       seq path int    true "The host's seq in the task"
// @Success     200 {object} BulkTaskHostResponse
// @Failure     400 {object} map[string]string "bad seq"
// @Failure     403 {object} map[string]string
// @Failure     404 {object} map[string]string
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/bulk_tasks/{id}/hosts/{seq} [get]
func getBulkTaskHost(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		res, err := ops.GetBulkTaskHost.Do(c.Request.Context(), restCaller(c), &operations.BulkTaskHostRequest{
			BulkTaskRequest: bulkTaskTarget(c), Seq: c.Param("seq"),
		})
		if err != nil {
			writeOpJSONError(c, err)
			return
		}
		out := BulkTaskHostResponse{BulkTaskHostView: *res}
		if res.Reply != nil {
			row := bulkExecRow(*res.Reply)
			out.Result = &row
		}
		c.JSON(http.StatusOK, out)
	}
}

// cancelBulkTask cancels the hosts of a bulk task not started yet.
//
// @Summary     Cancel a bulk task
// @Description Hosts not started yet are cancelled. Running hosts finish: what was
// @Description already sent to an agent cannot be stopped. Cancelling a finished
// @Description task changes nothing.
// @Tags        bulk-tasks
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       id  path string true "Bulk task ID"
// @Success     200 {object} operations.BulkTaskView
// @Failure     403 {object} map[string]string
// @Failure     404 {object} map[string]string
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/bulk_tasks/{id}/cancel [post]
func cancelBulkTask(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		req := bulkTaskTarget(c)
		res, err := ops.CancelBulkTask.Do(c.Request.Context(), restCaller(c), &req)
		writeOpResult(c, http.StatusOK, res, err)
	}
}

// retryBulkTask repeats a finished bulk task on some of its hosts.
//
// @Summary     Retry a bulk task
// @Description Starts a new task (retry_of names the old one) on the hosts in the
// @Description given states: failed and offline by default. On unknown hosts it may
// @Description have taken effect already, so they are repeated only when named. codes
// @Description narrows it further.
// @Tags        bulk-tasks
// @Accept      json
// @Produce     json
// @Param       pid  path string               true  "Project ID"
// @Param       id   path string               true  "Bulk task ID"
// @Param       body body BulkTaskRetryRequest false "Host states to repeat"
// @Success     202 {object} operations.BulkTaskView "the new task"
// @Failure     400 {object} map[string]string "bad body or states"
// @Failure     403 {object} map[string]string
// @Failure     404 {object} map[string]string
// @Failure     409 {object} map[string]string "still running, already being retried, no such host, or the command had environment values"
// @Failure     429 {object} map[string]string
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/bulk_tasks/{id}/retry [post]
func retryBulkTask(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		req := operations.RetryBulkTaskRequest{BulkTaskRequest: bulkTaskTarget(c)}
		if c.Request.ContentLength != 0 {
			var body BulkTaskRetryRequest
			if err := c.ShouldBindJSON(&body); err != nil {
				check := ops.RetryBulkTask.Check(c.Request.Context(), restCaller(c), &req)
				writeUnparsed(c, check, http.StatusBadRequest, gin.H{"error": "invalid body: " + err.Error()})
				return
			}
			req.States, req.Codes = body.States, body.Codes
		}
		res, err := ops.RetryBulkTask.Do(c.Request.Context(), restCaller(c), &req)
		writeOpResult(c, http.StatusAccepted, res, err)
	}
}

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
		hub.Publish(BulkTaskScope(projectID, taskID), BulkTaskNotifyEvent, map[string]string{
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
	// cancelled, each alone or narrowed by a code (failed:!needs_approval
	// is failed with any other code). Default: failed and offline.
	States []string `json:"states,omitempty"`
	// Codes, when given, are the codes a host must have one of, such as
	// needs_approval or incompatible.
	Codes []string `json:"codes,omitempty"`
	// Plugin tasks: approves the scope change with scope_digest and
	// repeats only the hosts that wait for that approval.
	scopeApprovalJSON
}

// registerV1BulkTaskRoutes mounts the stored bulk tasks. The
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
	g.POST("/:id/restore", restoreBulkTask(ops))

	updates := engine.Group("/api/v1/projects/:pid/package_updates", rbac.RequireAuth())
	updates.POST("/check", checkPackageUpdates(ops))
	updates.POST("/install", installPackageUpdates(ops))
}

func bulkTaskTarget(c *gin.Context) operations.BulkTaskRequest {
	return operations.BulkTaskRequest{Project: c.Param("pid"), ID: c.Param("id")}
}

// writeOpResult answers with body, or with err as JSON.
func writeOpResult(c *gin.Context, status int, body any, err error) {
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(status, body)
}

// listBulkTasks lists a project's bulk tasks.
//
// @Summary     List bulk tasks
// @Description Newest first. Lists only the kinds of task the caller may run
// @Description (exec, package_check, package_install and those of SSH keys need hosts:exec, agent_upgrade
// @Description hosts:upgrade, plugin_install and plugin_upgrade plugins:manage, host_report hosts:read);
// @Description others are left out.
// @ID          bulk_task_list
// @Tags        bulk-tasks
// @Produce     json
// @Param       pid    path  string true  "Project ID"
// @Param       kind   query string false "only these kinds, separated by commas: exec, connect_check, agent_upgrade, plugin_install, plugin_upgrade, package_check, package_install, ssh_key_add, ssh_key_remove, ssh_key_restore, file_send, file_restore, file_delete, file_trash, host_report"
// @Param       active query bool   false "unfinished tasks only"
// @Param       script_id query string false "only the runs of this script"
// @Param       host_id query string false "only the tasks of this host"
// @Param       limit  query int    false "page size (default 50, max 200)"
// @Param       cursor query string false "next_cursor of the previous page"
// @Success     200 {object} BulkTasksResponse
// @Failure     400 {object} errorJSON "bad kind, active, limit or cursor"
// @Failure     403 {object} deniedJSON
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/bulk_tasks [get]
func listBulkTasks(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		res, err := ops.ListBulkTasks.Do(c.Request.Context(), restCaller(c), &operations.ListBulkTasksRequest{
			Project: c.Param("pid"), Kind: c.Query("kind"), Active: c.Query("active"), Script: c.Query("script_id"), Host: c.Query("host_id"), ListPage: listPage(c),
		})
		if err != nil {
			writeError(c, err)
			return
		}
		c.JSON(http.StatusOK, BulkTasksResponse{Tasks: res.Tasks, NextCursor: res.NextCursor})
	}
}

// getBulkTask returns one bulk task.
//
// @Summary     Get a bulk task
// @Description With its counts per host state and code, and what was asked for: for a
// @Description command, the command, args, cwd, timeout_ms, the interpreter of a script and the names of its
// @Description environment variables (never their values); for an agent upgrade, the
// @Description target; for a plugin, its version, digest, grant and approval.
// @Description Needs the permission for the kind of the task, as in the list: hosts:exec is that of commands.
// @ID          bulk_task_get
// @Tags        bulk-tasks
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       id  path string true "Task ID"
// @Success     200 {object} operations.BulkTaskView
// @Failure     403 {object} deniedJSON
// @Failure     404 {object} errorJSON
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
// @Description In request order. A host that ran a command has its exit_code and the first
// @Description 200 bytes of its output (stderr if it failed and wrote any, else stdout), an
// @Description agent upgrade its progress (upgrade), a plugin install or upgrade its outcome (plugin).
// @Description Host states: queued, running, succeeded, failed, offline (nothing was
// @Description sent), cancelled (nothing was sent), unknown (the server stopped or lost
// @Description the agent after it may have sent the request, which may have taken effect).
// @Description Needs the permission for the kind of the task, as in the list: hosts:exec is that of commands.
// @ID          bulk_task_hosts
// @Tags        bulk-tasks
// @Produce     json
// @Param       pid    path  string true  "Project ID"
// @Param       id     path  string true  "Task ID"
// @Param       state  query string false "only these states, separated by commas; failed:needs_approval is failed with that code, failed:!needs_approval with any other, and | separates several codes"
// @Param       code   query string false "only these codes, separated by commas"
// @Param       limit  query int    false "page size (default 50, max 200)"
// @Param       cursor query string false "next_cursor of the previous page"
// @Success     200 {object} BulkTaskHostsResponse
// @Failure     400 {object} errorJSON "bad state, limit or cursor"
// @Failure     403 {object} deniedJSON
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/bulk_tasks/{id}/hosts [get]
func listBulkTaskHosts(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		res, err := ops.ListBulkTaskHosts.Do(c.Request.Context(), restCaller(c), &operations.ListBulkTaskHostsRequest{
			BulkTaskRequest: bulkTaskTarget(c), State: c.Query("state"), Code: c.Query("code"), ListPage: listPage(c),
		})
		if err != nil {
			writeError(c, err)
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
// @Description Needs the permission for the kind of the task, as in the list: hosts:exec is that of commands.
// @ID          bulk_task_host
// @Tags        bulk-tasks
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       id  path string true "Task ID"
// @Param       seq path int    true "The host's seq in the task" example(0)
// @Success     200 {object} BulkTaskHostResponse
// @Failure     400 {object} errorJSON "bad seq"
// @Failure     403 {object} deniedJSON
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/bulk_tasks/{id}/hosts/{seq} [get]
func getBulkTaskHost(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		res, err := ops.GetBulkTaskHost.Do(c.Request.Context(), restCaller(c), &operations.BulkTaskHostRequest{
			BulkTaskRequest: bulkTaskTarget(c), Seq: c.Param("seq"),
		})
		if err != nil {
			writeError(c, err)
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
// @Description Needs the permission for the kind of the task, as in the list: hosts:exec is that of commands.
// @ID          bulk_task_cancel
// @Tags        bulk-tasks
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       id  path string true "Task ID"
// @Success     200 {object} operations.BulkTaskView
// @Failure     403 {object} deniedJSON
// @Failure     404 {object} errorJSON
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
// @Description given states: failed and offline by default, for a deletion also cancelled. On unknown hosts it may
// @Description have taken effect already, so they are repeated only when named. codes
// @Description narrows it further. For a plugin task, confirm_scope_change with a
// @Description scope_digest approves that change and repeats only the hosts waiting for
// @Description it; without them the approval of the first task still counts. The same
// @Description plugin build is sent again. A task that deletes files or moves them to the
// @Description trash is retried only once: retried_as names the task to go on from.
// @Description Needs the permission for the kind of the task, as in the list: hosts:exec is that of commands.
// @ID          bulk_task_retry
// @Tags        bulk-tasks
// @Accept      json
// @Produce     json
// @Param       pid  path string               true  "Project ID"
// @Param       id   path string               true  "Task ID"
// @Param       body body BulkTaskRetryRequest false "Host states to repeat"
// @Success     202 {object} operations.BulkTaskView "the new task"
// @Failure     400 {object} errorJSON "bad body or states"
// @Failure     403 {object} deniedJSON
// @Failure     404 {object} errorJSON
// @Failure     409 {object} errorJSON "still running, already being retried, a deletion that was retried before, no such host, the command had environment values, or the plugin build is refused or gone"
// @Failure     429 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/bulk_tasks/{id}/retry [post]
func retryBulkTask(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		req := operations.RetryBulkTaskRequest{BulkTaskRequest: bulkTaskTarget(c)}
		if c.Request.ContentLength != 0 {
			var body BulkTaskRetryRequest
			if err := c.ShouldBindJSON(&body); err != nil {
				check := ops.RetryBulkTask.Check(c.Request.Context(), restCaller(c), &req)
				writeUnparsed(c, check, "invalid body: %s", err)
				return
			}
			req.States, req.Codes, req.ScopeApproval = body.States, body.Codes, body.approval()
		}
		res, err := ops.RetryBulkTask.Do(c.Request.Context(), restCaller(c), &req)
		writeOpResult(c, http.StatusAccepted, res, err)
	}
}

// restoreBulkTask puts back what a bulk task replaced.
//
// @Summary     Restore the files a bulk task replaced
// @Description Puts the old files of a task of kind ssh_key_add, ssh_key_remove or file_send back, on
// @Description the hosts that kept a copy. A file that was changed since stays as it is, with the code
// @Description changed_since or target_changed. The answer is a bulk task of kind ssh_key_restore or
// @Description file_restore. Needs the permission for the kind of the task: hosts:exec for keys,
// @Description files:write for a file.
// @ID          bulk_task_restore
// @Tags        bulk-tasks
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       id  path string true "ID of the task to undo"
// @Success     202 {object} operations.BulkTaskView
// @Failure     400 {object} errorJSON "a task of this kind keeps no old files"
// @Failure     403 {object} deniedJSON
// @Failure     404 {object} errorJSON "no such task"
// @Failure     409 {object} errorJSON "the task still runs, or replaced no file"
// @Failure     429 {object} errorJSON "rate limited"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/bulk_tasks/{id}/restore [post]
func restoreBulkTask(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		res, err := ops.RestoreBulkTask.Do(c.Request.Context(), restCaller(c), &operations.RestoreBulkTaskRequest{BulkTaskRequest: bulkTaskTarget(c)})
		writeOpResult(c, http.StatusAccepted, res, err)
	}
}

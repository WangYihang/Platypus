package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
)

// ScriptChange is the body of a change of a script.
type ScriptChange struct {
	// Revision is that of the script the change was made on. When it is not
	// the present one, nothing is changed.
	Revision int64 `json:"revision" binding:"required" example:"3"`
	operations.ScriptFields
}

// ScriptRun is the body of a run; it may be empty.
type ScriptRun struct {
	// AgentIDs are the hosts to run it on, at most 500. Default: the hosts
	// of the script.
	AgentIDs []string `json:"agent_ids,omitempty"`
	// Revision, when given, is the only one to run.
	Revision int64 `json:"revision,omitempty"`
}

// RegisterV1ScriptRoutes mounts the saved scripts and returns the service
// whose RunScriptSchedules begins those that are due. The routes only
// authenticate; the operations authorize.
func RegisterV1ScriptRoutes(engine *gin.Engine, links *core.AgentLinkService, rbac *RBAC, tasks *operations.BulkTasks) *operations.Service {
	ops := operations.New(operations.Deps{DB: rbac.storage, Links: links, Limiter: rbac.RPCThrottle(), BulkTasks: tasks})
	g := engine.Group("/api/v1/projects/:pid", rbac.RequireAuth())
	g.GET("/scripts", listScripts(ops))
	g.POST("/scripts", createScript(ops))
	g.GET("/script_hosts", scriptHosts(ops))
	g.GET("/ready_scripts", readyScripts(ops))
	g.GET("/hosts/:hid/new_host_runs", newHostRuns(ops))
	g.GET("/scripts/:id", getScript(ops))
	g.PATCH("/scripts/:id", updateScript(ops))
	g.DELETE("/scripts/:id", deleteScript(ops))
	g.POST("/scripts/:id/run", runScript(ops))
	return ops
}

func scriptRequest(c *gin.Context) operations.ScriptRequest {
	return operations.ScriptRequest{Project: c.Param("pid"), ID: c.Param("id")}
}

// listScripts lists a project's scripts.
//
// @Summary     List scripts
// @Description The oldest first, each with its latest run, without their text. Needs hosts:exec.
// @ID          script_list
// @Tags        scripts
// @Produce     json
// @Param       pid    path  string true  "Project ID"
// @Param       limit  query int    false "page size (default 50, max 200)"
// @Param       cursor query string false "next_cursor of the previous page"
// @Success     200 {object} operations.ScriptsPage
// @Failure     400 {object} errorJSON "bad limit or cursor"
// @Failure     403 {object} deniedJSON
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/scripts [get]
func listScripts(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		res, err := ops.ListScripts.Do(c.Request.Context(), restCaller(c), &operations.ListScriptsRequest{Project: c.Param("pid"), ListPage: listPage(c)})
		writeOpResult(c, http.StatusOK, res, err)
	}
}

// scriptHosts counts the hosts a script would run on.
//
// @Summary     Count the hosts of a script
// @Description Those in scope now that have the interpreter's system, and the others, which a
// @Description run leaves out. Needs hosts:exec.
// @ID          script_hosts
// @Tags        scripts
// @Produce     json
// @Param       pid         path  string true  "Project ID"
// @Param       interpreter query string true  "sh, bash, python3 or powershell" example(bash)
// @Param       tag         query string false "only hosts with this tag"
// @Param       not_tag     query string false "only hosts without this tag"
// @Success     200 {object} operations.ScriptHosts
// @Failure     400 {object} errorJSON "bad interpreter or tag"
// @Failure     403 {object} deniedJSON
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/script_hosts [get]
func scriptHosts(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		res, err := ops.ScriptHosts.Do(c.Request.Context(), restCaller(c), &operations.ScriptHostsRequest{
			Project: c.Param("pid"), Interpreter: c.Query("interpreter"),
			Scope: storage.AlertScope{Tag: c.Query("tag"), NotTag: c.Query("not_tag")},
		})
		writeOpResult(c, http.StatusOK, res, err)
	}
}

// readyScripts lists the scripts that come with the server.
//
// @Summary     List the ready-made scripts
// @Description They come with the server, each with its text and, in English and Chinese, what it
// @Description does. To run one, save a copy of it as a script with the interpreter sh. Needs hosts:exec.
// @ID          ready_script_list
// @Tags        scripts
// @Produce     json
// @Param       pid path string true "Project ID"
// @Success     200 {object} operations.ReadyScripts
// @Failure     403 {object} deniedJSON
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/ready_scripts [get]
func readyScripts(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		res, err := ops.ReadyScripts.Do(c.Request.Context(), restCaller(c), &operations.ReadyScriptsRequest{Project: c.Param("pid")})
		writeOpResult(c, http.StatusOK, res, err)
	}
}

// newHostRuns lists the scripts that ran on a host because it was new.
//
// @Summary     List the scripts that ran on a new host
// @Description The first one first, each with how it ended. A script with new_hosts runs once on
// @Description each host that is approved after that was turned on. Needs hosts:exec.
// @ID          new_host_runs
// @Tags        scripts
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Success     200 {object} operations.NewHostRuns
// @Failure     403 {object} deniedJSON
// @Failure     404 {object} errorJSON "no such host"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/new_host_runs [get]
func newHostRuns(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		res, err := ops.NewHostRuns.Do(c.Request.Context(), restCaller(c), &operations.NewHostRunsRequest{
			HostTarget: operations.HostTarget{Project: c.Param("pid"), Host: c.Param("hid")},
		})
		writeOpResult(c, http.StatusOK, res, err)
	}
}

// createScript saves a new script.
//
// @Summary     Create a script
// @Description With a schedule it also runs by itself, with the right of who saved it last. With
// @Description new_hosts it runs once on each host that is approved from then on.
// @Description Needs hosts:exec.
// @ID          script_create
// @Tags        scripts
// @Accept      json
// @Produce     json
// @Param       pid  path string                  true "Project ID"
// @Param       body body operations.ScriptFields true "name and text are required"
// @Success     201 {object} operations.ScriptView
// @Failure     400 {object} errorJSON "bad name, text, interpreter, timeout, scope or schedule"
// @Failure     403 {object} deniedJSON
// @Failure     404 {object} errorJSON "no such project"
// @Failure     409 {object} errorJSON "the project has as many as it may"
// @Security    BearerAuth
// @x-example   {"name": "Clean the package cache", "text": "apt-get clean", "interpreter": "sh", "scope": {"tag": "env=prod"}}
// @Router      /api/v1/projects/{pid}/scripts [post]
func createScript(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		var body operations.ScriptFields
		if err := c.ShouldBindJSON(&body); err != nil {
			badRequest(c, "invalid json: %v", err)
			return
		}
		res, err := ops.CreateScript.Do(c.Request.Context(), restCaller(c), &operations.CreateScriptRequest{Project: c.Param("pid"), ScriptFields: body})
		writeOpResult(c, http.StatusCreated, res, err)
	}
}

// getScript returns a script with its text.
//
// @Summary     Get a script
// @Description With its text and its latest run. Needs hosts:exec.
// @ID          script_get
// @Tags        scripts
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       id  path string true "Script ID"
// @Success     200 {object} operations.ScriptView
// @Failure     403 {object} deniedJSON
// @Failure     404 {object} errorJSON "no such script"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/scripts/{id} [get]
func getScript(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		req := scriptRequest(c)
		res, err := ops.GetScript.Do(c.Request.Context(), restCaller(c), &req)
		writeOpResult(c, http.StatusOK, res, err)
	}
}

// updateScript saves a change of a script.
//
// @Summary     Change a script
// @Description Absent fields stay; scope and schedule are replaced as a whole. From then on the
// @Description schedule runs with the right of the caller, whatever was changed, and starts again
// @Description if it had turned itself off. Runs under way keep the text they have. Needs hosts:exec.
// @ID          script_update
// @Tags        scripts
// @Accept      json
// @Produce     json
// @Param       pid  path string       true "Project ID"
// @Param       id   path string       true "Script ID"
// @Param       body body ScriptChange true "revision, and what to change"
// @Success     200 {object} operations.ScriptView
// @Failure     400 {object} errorJSON "bad name, text, interpreter, timeout, scope or schedule"
// @Failure     403 {object} deniedJSON
// @Failure     404 {object} errorJSON "no such script"
// @Failure     409 {object} errorJSON "somebody saved it meanwhile"
// @Security    BearerAuth
// @x-example   {"revision": 3, "text": "apt-get clean && apt-get autoremove -y"}
// @Router      /api/v1/projects/{pid}/scripts/{id} [patch]
func updateScript(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		var body ScriptChange
		if err := c.ShouldBindJSON(&body); err != nil {
			badRequest(c, "invalid json: %v", err)
			return
		}
		res, err := ops.UpdateScript.Do(c.Request.Context(), restCaller(c), &operations.UpdateScriptRequest{
			ScriptRequest: scriptRequest(c), Revision: body.Revision, ScriptFields: body.ScriptFields,
		})
		writeOpResult(c, http.StatusOK, res, err)
	}
}

// deleteScript deletes a script.
//
// @Summary     Delete a script
// @Description Its runs stay, and those under way go on. Needs hosts:exec.
// @ID          script_delete
// @Tags        scripts
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       id  path string true "Script ID"
// @Success     200 {object} operations.DeletedScript
// @Failure     403 {object} deniedJSON
// @Failure     404 {object} errorJSON "no such script"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/scripts/{id} [delete]
func deleteScript(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		req := scriptRequest(c)
		res, err := ops.DeleteScript.Do(c.Request.Context(), restCaller(c), &req)
		writeOpResult(c, http.StatusOK, res, err)
	}
}

// runScript runs a script now.
//
// @Summary     Run a script
// @Description On its own hosts, or on those named. Hosts of another system than the
// @Description interpreter's are left out. The answer is the bulk task that runs it, as the caller.
// @Description Needs hosts:exec.
// @ID          script_run
// @Tags        scripts
// @Accept      json
// @Produce     json
// @Param       pid  path string    true  "Project ID"
// @Param       id   path string    true  "Script ID"
// @Param       body body ScriptRun false "where to run it"
// @Success     202 {object} operations.BulkTaskView
// @Failure     400 {object} errorJSON "invalid body, too many hosts, or one that is not in the project"
// @Failure     403 {object} deniedJSON
// @Failure     404 {object} errorJSON "no such script"
// @Failure     409 {object} errorJSON "somebody saved it meanwhile, or there is no host to run it on"
// @Failure     429 {object} errorJSON "rate limited"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/scripts/{id}/run [post]
func runScript(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		var body ScriptRun
		if c.Request.ContentLength != 0 {
			if err := c.ShouldBindJSON(&body); err != nil {
				badRequest(c, "invalid json: %v", err)
				return
			}
		}
		res, err := ops.RunScript.Do(c.Request.Context(), restCaller(c), &operations.RunScriptRequest{
			ScriptRequest: scriptRequest(c), Agents: body.AgentIDs, Revision: body.Revision,
		})
		writeOpResult(c, http.StatusAccepted, res, err)
	}
}

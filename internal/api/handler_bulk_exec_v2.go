package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/operations"
)

// BulkExecRequest is the JSON body shape for the bulk exec endpoint.
// Same fan-out semantics as BulkPluginCallRequest but routed through
// RpcRequest_Exec — every operator-visible "run this command on N
// hosts" UI hits this single endpoint.
type BulkExecRequest struct {
	AgentIDs []string `json:"agent_ids"`
	Command  string   `json:"command"`
	Args     []string `json:"args,omitempty"`
	// Shell takes command as a line for the shell of each host:
	// `sh -c`, on Windows `cmd /c`. args must be empty then.
	Shell bool              `json:"shell,omitempty"`
	CWD   string            `json:"cwd,omitempty"`
	Env   map[string]string `json:"env,omitempty"`
	// TimeoutMS bounds the command on each host: 0 means 30 s, and
	// more than 5 min is lowered to 5 min.
	TimeoutMS      uint32 `json:"timeout_ms,omitempty"`
	MaxConcurrency int    `json:"max_concurrency,omitempty"`
	// Selector is how the caller chose agent_ids, e.g.
	// "tag:env=prod,tag:role=db". Recorded in the activity log only:
	// the command goes to agent_ids.
	Selector string `json:"selector,omitempty"`
	// Async answers 202 with the stored bulk task at once instead of
	// waiting for the hosts.
	Async bool `json:"async,omitempty"`
}

// BulkExecResult mirrors v2pb.ExecResponse projected onto the
// per-agent row. ok=true means the transport completed and the
// agent reported back — exit_code may still be non-zero (the
// command ran but failed). The error field captures
// transport/offline failures only; service-level command failures
// surface via exit_code + stderr instead.
//
// stdout and stderr are base64 (JSON []byte), each clipped to 16 KiB;
// *_truncated says whether it was clipped and *_bytes is the size of
// the full output.
type BulkExecResult struct {
	AgentID  string `json:"agent_id"`
	Ok       bool   `json:"ok"`
	ExitCode int32  `json:"exit_code,omitempty"`
	// Base64, as Go encodes []byte, each cut to 16 KiB.
	Stdout          []byte `json:"stdout,omitempty" swaggertype:"string" format:"base64"`
	Stderr          []byte `json:"stderr,omitempty" swaggertype:"string" format:"base64"`
	StdoutTruncated bool   `json:"stdout_truncated,omitempty"`
	StderrTruncated bool   `json:"stderr_truncated,omitempty"`
	// Size of the full output.
	StdoutBytes int    `json:"stdout_bytes,omitempty"`
	StderrBytes int    `json:"stderr_bytes,omitempty"`
	Error       string `json:"error,omitempty"`
}

type BulkExecResponse struct {
	Results []BulkExecResult `json:"results"`
}

// v2BulkExec adapts POST /agents/bulk/exec to the bulk_exec
// operation, which authorizes every agent and fans the command out.
//
// @Summary     Bulk command exec across N agents
// @Description Runs the same command on every agent_id in parallel: the program
// @Description command with args or, with "shell": true, the line command through
// @Description `sh -c`, on Windows hosts `cmd /c`.
// @Description ok=true means the agent ran the command and reported back; a
// @Description non-zero exit_code does NOT flip ok to false (that's a successful
// @Description round-trip with a structured "command failed" outcome). Use the
// @Description `error` field to detect transport / agent_offline failures
// @Description (an offline agent's error starts with "agent_offline:").
// @Description Limits: at most 500 agent_ids (else 400); timeout_ms defaults to
// @Description 30000 and is lowered to at most 300000; each host's stdout and stderr
// @Description are clipped to 16 KiB (see *_truncated and *_bytes).
// @Description selector is recorded in the activity log only. An agent_id named
// @Description twice runs the command once and gets a row each time.
// @Description The command (sealed; env values are deleted when it ends) and each
// @Description host's output (as sent) are stored as a bulk task: see
// @Description /projects/{pid}/bulk_tasks. With "async": true the call answers 202
// @Description with that task at once.
// @ID          bulk_exec
// @Tags        bulk-rpc
// @Accept      json
// @Produce     json
// @Param       pid  path string           true "Project ID"
// @Param       body body BulkExecRequest  true "Bulk exec request"
// @Success     200 {object} BulkExecResponse
// @Success     202 {object} operations.BulkTaskView "async: the stored task"
// @Failure     400 {object} errorJSON "invalid body / agent_ids (none, or more than 500) / command"
// @Failure     403 {object} deniedJSON "agent not in project"
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/agents/bulk/exec [post]
func v2BulkExec(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req BulkExecRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			badRequest(c, "invalid body: %s", err)
			return
		}
		res, err := ops.BulkExec.Do(c.Request.Context(), restCaller(c), &operations.BulkExecRequest{
			BulkRequest:     bulkTargets(c, req.AgentIDs, req.MaxConcurrency, req.Selector),
			Command:         req.Command,
			Args:            req.Args,
			Shell:           req.Shell,
			Cwd:             req.CWD,
			Env:             req.Env,
			TimeoutMs:       req.TimeoutMS,
			BulkTaskOptions: operations.BulkTaskOptions{Async: req.Async},
		})
		if err != nil {
			writeError(c, err)
			return
		}
		log.L.Info("http.rpc.bulk.exec",
			"project_id", c.Param("pid"),
			"agents", len(req.AgentIDs),
		)
		if res.Task != nil {
			c.JSON(http.StatusAccepted, res.Task)
			return
		}
		out := BulkExecResponse{Results: make([]BulkExecResult, len(res.Replies))}
		for i, r := range res.Replies {
			out.Results[i] = bulkExecRow(r)
		}
		c.JSON(http.StatusOK, out)
	}
}

// bulkExecRow projects one agent's reply onto its result row.
func bulkExecRow(r operations.BulkReply) BulkExecResult {
	row := BulkExecResult{AgentID: r.AgentID, Error: r.Err}
	if r.Err != "" {
		return row
	}
	ex := r.Resp.GetExec()
	switch {
	case ex == nil:
		row.Error = "unexpected_response_type"
	case ex.GetError() != "":
		row.Error = ex.GetError()
	default:
		row.Ok = true
		row.ExitCode = ex.GetExitCode()
		row.Stdout = ex.GetStdout()
		row.Stderr = ex.GetStderr()
		if o := r.Exec; o != nil {
			row.StdoutTruncated, row.StderrTruncated = o.StdoutTruncated, o.StderrTruncated
			row.StdoutBytes, row.StderrBytes = o.StdoutBytes, o.StderrBytes
		}
	}
	return row
}

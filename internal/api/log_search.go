package api

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
)

type logSearchBody struct {
	AgentIDs []string `json:"agent_ids" binding:"required"`
	// Selector is how the hosts were chosen, for the activity log only.
	Selector string `json:"selector,omitempty" example:"tag=web"`
	Text     string `json:"text" binding:"required" example:"A-10023"`
	Source   string `json:"source" binding:"required" enums:"journal,file,container" example:"file"`
	// Name is a service of the journal (may be empty), the path of a file, or the
	// name of a container.
	Name  string    `json:"name,omitempty" example:"/var/log/nginx/error.log"`
	Since time.Time `json:"since" binding:"required" example:"2026-01-31T07:00:00Z"`
	Until time.Time `json:"until" binding:"required" example:"2026-01-31T08:00:00Z"`
}

// logSearchEvent is one line of a search: what a host has, or as the last one
// the result or why the search failed.
type logSearchEvent struct {
	Host   *operations.LogSearchHost `json:"host,omitempty"`
	Result *operations.LogSearchEnd  `json:"result,omitempty"`
	Error  string                    `json:"error,omitempty"`
	Code   string                    `json:"code,omitempty"`
}

// SearchLogs handles POST /projects/:pid/logs/search.
//
// @Summary     Search the logs of many hosts
// @Description Looks for a text, upper and lower case alike, in the journal, in a file with its
// @Description rotated files, or in the log of a container by name, on up to 100 Linux hosts and
// @Description over at most 7 days. The logs are read on the hosts now, and nothing of them is
// @Description stored. The answer has a line of JSON with host for each host as it is done; the
// @Description last line has result, or error and code. A search that fails before the first line
// @Description answers with a status as usual. Closing the request ends it on the hosts too. A
// @Description host reads for at most 30 seconds and 256 MiB of files, and all hosts together
// @Description give at most 5000 entries; stopped says when there is more. Secrets are masked by
// @Description the inventory policy before the text is compared. The text is kept in the activity
// @Description log, for those with inventory:history. One search runs per person. Needs files:read.
// @Description Rate limited.
// @ID          search_logs
// @Tags        files
// @Accept      json
// @Produce     application/x-ndjson,json
// @Param       pid  path string        true "Project ID"
// @Param       body body logSearchBody true "What to look for, and where"
// @Success     200 {object} logSearchEvent "one per line"
// @Failure     400 {object} errorJSON "invalid body"
// @Failure     403 {object} deniedJSON "missing files:read"
// @Failure     404 {object} errorJSON "no such host"
// @Failure     409 {object} errorJSON "another search of yours is running (already_running)"
// @Failure     429 {object} errorJSON "rate limited"
// @Failure     503 {object} errorJSON "too many searches are running (unavailable)"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/logs/search [post]
func (h *HostsHandler) SearchLogs(c *gin.Context) {
	caller, req := restCaller(c), &operations.LogSearchRequest{Project: c.Param("pid")}
	var body logSearchBody
	if err := c.ShouldBindJSON(&body); err != nil {
		writeUnparsed(c, h.ops.SearchLogs.Check(c.Request.Context(), caller, req), "%s", err)
		return
	}
	req.Agents, req.Selector, req.Text = body.AgentIDs, body.Selector, body.Text
	req.Source, req.Name, req.Since, req.Until = body.Source, body.Name, body.Since, body.Until
	lines := ndjson{c: c}
	req.OnHost = func(host *operations.LogSearchHost) { lines.send(logSearchEvent{Host: host}) }
	res, err := h.ops.SearchLogs.Do(c.Request.Context(), caller, req)
	switch {
	case err == nil:
		lines.send(logSearchEvent{Result: res})
	case lines.started:
		lines.send(logSearchEvent{Error: err.Error(), Code: string(operations.KindOf(err))})
	default:
		writeError(c, err)
	}
}

// ndjsonPatience is how long a client may take for a line. The computer may be
// asleep, and a search holds a place that others wait for.
var ndjsonPatience = 30 * time.Second

// ndjson answers with a line of JSON at a time.
type ndjson struct {
	c       *gin.Context
	started bool
}

func (n *ndjson) send(v any) {
	if !n.started {
		n.started = true
		n.c.Header("Content-Type", "application/x-ndjson; charset=utf-8")
		n.c.Header("Cache-Control", "no-store")
		n.c.Header("X-Accel-Buffering", "no") // nginx would keep the lines back
	}
	out := http.NewResponseController(n.c.Writer)
	_ = out.SetWriteDeadline(time.Now().Add(ndjsonPatience))
	defer func() { _ = out.SetWriteDeadline(time.Time{}) }() // the connection may be used again
	_ = json.NewEncoder(n.c.Writer).Encode(v)
	n.c.Writer.Flush()
}

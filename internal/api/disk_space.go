package api

import (
	"encoding/json"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
)

// GetHostDiskSpace handles GET /projects/:pid/hosts/:hid/disk-space.
//
// @Summary     What uses the space of a file system
// @Description Without mountpoint: file_systems, asked from the host now, each with when it
// @Description was last searched and how long that took. When the host cannot be searched,
// @Description unavailable says why, and file_systems are those searched before.
// @Description With mountpoint: result, the last search of that file system, or 404 when
// @Description there was none. Needs files:read.
// @ID          get_host_disk_space
// @Tags        files
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Param       mountpoint query string false "Mount point of a file system"
// @Param       path query string false "Only this directory of the tree"
// @Success     200 {object} operations.HostDiskSpace
// @Failure     400 {object} errorJSON "path without mountpoint"
// @Failure     403 {object} deniedJSON "missing files:read"
// @Failure     404 {object} errorJSON "no such host, never searched, or path is not listed"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/disk-space [get]
func (h *HostsHandler) GetHostDiskSpace(c *gin.Context) {
	res, err := h.ops.GetHostDiskSpace.Do(c.Request.Context(), restCaller(c), &operations.HostDiskSpaceRequest{
		HostTarget: restHostTarget(c), Mountpoint: c.Query("mountpoint"), Path: c.Query("path"),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	writeInventoryJSON(c, res)
}

type diskSpaceSearchBody struct {
	Mountpoint string `json:"mountpoint" binding:"required" example:"/"`
}

// diskSpaceEvent is one line of a search: progress, or as the last one the
// result or why it failed.
type diskSpaceEvent struct {
	Progress *operations.DiskSpaceProgress `json:"progress,omitempty"`
	Result   *operations.DiskSpaceResult   `json:"result,omitempty"`
	Error    string                        `json:"error,omitempty"`
	Code     string                        `json:"code,omitempty"`
}

// SearchHostDiskSpace handles POST /projects/:pid/hosts/:hid/disk-space/search.
//
// @Summary     Search what uses the space of a file system
// @Description The agent reads the names and sizes of all files of the file system, for at
// @Description most 10 minutes. The answer has a line of JSON every second with progress; the
// @Description last line has result, or error and code. A search that fails before the first
// @Description line answers with a status as usual. Closing the request cancels the search,
// @Description and the result of the last one is kept. One search runs per host. Needs
// @Description files:read. Rate limited.
// @ID          search_host_disk_space
// @Tags        files
// @Accept      json
// @Produce     application/x-ndjson,json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Param       body body diskSpaceSearchBody true "The file system"
// @Success     200 {object} diskSpaceEvent "one per line"
// @Failure     400 {object} errorJSON "invalid body, or a network file system"
// @Failure     403 {object} deniedJSON "missing files:read"
// @Failure     404 {object} errorJSON "no such host or file system, or the host is offline"
// @Failure     409 {object} errorJSON "a search runs on the host (already_running), or its agent is too old (needs_agent_upgrade)"
// @Failure     429 {object} errorJSON "rate limited"
// @Failure     501 {object} errorJSON "the host does not run Linux"
// @Failure     502 {object} errorJSON "the agent failed"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/disk-space/search [post]
func (h *HostsHandler) SearchHostDiskSpace(c *gin.Context) {
	caller, req := restCaller(c), &operations.SearchDiskSpaceRequest{HostTarget: restHostTarget(c)}
	var body diskSpaceSearchBody
	if err := c.ShouldBindJSON(&body); err != nil {
		writeUnparsed(c, h.ops.SearchHostDiskSpace.Check(c.Request.Context(), caller, req), "%s", err)
		return
	}
	req.Mountpoint = body.Mountpoint
	started, lines := false, json.NewEncoder(c.Writer)
	send := func(e diskSpaceEvent) {
		if !started {
			started = true
			c.Header("Content-Type", "application/x-ndjson; charset=utf-8")
			c.Header("Cache-Control", "no-store")
			c.Header("X-Accel-Buffering", "no") // nginx would keep the lines back
		}
		_ = lines.Encode(e)
		c.Writer.Flush()
	}
	req.OnProgress = func(p operations.DiskSpaceProgress) { send(diskSpaceEvent{Progress: &p}) }
	res, err := h.ops.SearchHostDiskSpace.Do(c.Request.Context(), caller, req)
	switch {
	case err == nil:
		send(diskSpaceEvent{Result: res})
	case started:
		send(diskSpaceEvent{Error: err.Error(), Code: string(operations.KindOf(err))})
	default:
		writeError(c, err)
	}
}

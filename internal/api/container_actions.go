package api

import (
	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
)

// GetContainerLogs handles GET /projects/:pid/hosts/:hid/containers/:cid/logs.
//
// @Summary     Last lines of a container's log
// @Description Reads the last lines from the host now, oldest first, from Docker or Podman. Nothing
// @Description is stored. To follow the log, ask again with the time of the last line as since and
// @Description replace the lines from that time on. A line is cut at 8 KiB, and all together have
// @Description at most 2 MiB. Escape sequences and control characters are removed. A masked
// @Description inventory policy masks the secrets it recognizes; others stay. Needs files:read. Rate
// @Description limited.
// @ID          container_logs
// @Tags        inventory
// @Produce     json
// @Param       pid   path  string true  "Project ID"
// @Param       hid   path  string true  "Host ID"
// @Param       cid   path  string true  "Full ID of a container of the host's inventory"
// @Param       lines query int    false "How many lines at most (default 200, max 5000)"
// @Param       since query string false "Only lines from this time on, RFC 3339"
// @Success     200 {object} operations.ContainerLogs
// @Failure     400 {object} errorJSON "invalid id, lines or since"
// @Failure     403 {object} deniedJSON "missing files:read"
// @Failure     404 {object} errorJSON "no such host or container, or the host is offline"
// @Failure     409 {object} errorJSON "a container of Kubernetes"
// @Failure     429 {object} errorJSON "rate limited"
// @Failure     502 {object} errorJSON "the runtime refused, or sys-process is missing (plugin_not_installed)"
// @Failure     504 {object} errorJSON "no answer within 30 seconds"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/containers/{cid}/logs [get]
func (h *HostsHandler) GetContainerLogs(c *gin.Context) {
	res, err := h.ops.ContainerLogs.Do(c.Request.Context(), restCaller(c), &operations.ContainerLogsRequest{
		HostTarget: restHostTarget(c), Container: c.Param("cid"), Lines: c.Query("lines"), Since: c.Query("since"),
	})
	writeInventoryResult(c, res, err)
}

// StartContainer handles POST /projects/:pid/hosts/:hid/containers/:cid/start.
//
// @Summary     Start a container
// @Description Starts a container of Docker or Podman and collects the host's containers again. Needs
// @Description hosts:exec. Rate limited. Goes on when the client leaves; get_inventory_status shows it.
// @ID          start_container
// @Tags        inventory
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Param       cid path string true "Full ID of a container of the host's inventory"
// @Success     200 {object} operations.ContainerActionResult
// @Failure     400 {object} errorJSON "invalid id"
// @Failure     403 {object} deniedJSON "missing hosts:exec"
// @Failure     404 {object} errorJSON "no such host or container, or the host is offline"
// @Failure     409 {object} errorJSON "a container of Kubernetes, or something is being done to it"
// @Failure     429 {object} errorJSON "rate limited"
// @Failure     502 {object} errorJSON "the runtime refused, or sys-process is missing (plugin_not_installed)"
// @Failure     504 {object} errorJSON "not done after 2 minutes"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/containers/{cid}/start [post]
func (h *HostsHandler) StartContainer(c *gin.Context) {
	h.containerAction(c, h.ops.StartContainer)
}

// StopContainer handles POST /projects/:pid/hosts/:hid/containers/:cid/stop.
//
// @Summary     Stop a container
// @Description Stops a container of Docker or Podman and collects the host's containers again. One
// @Description made with --rm is deleted when it stops: then nothing is done and the answer is
// @Description would_delete, unless delete is true. Needs hosts:exec. Rate limited.
// @ID          stop_container
// @Tags        inventory
// @Produce     json
// @Param       pid    path  string true  "Project ID"
// @Param       hid    path  string true  "Host ID"
// @Param       cid    path  string true  "Full ID of a container of the host's inventory"
// @Param       delete query bool   false "Stop it even if that deletes it"
// @Success     200 {object} operations.ContainerActionResult
// @Failure     400 {object} errorJSON "invalid id"
// @Failure     403 {object} deniedJSON "missing hosts:exec"
// @Failure     404 {object} errorJSON "no such host or container, or the host is offline"
// @Failure     409 {object} errorJSON "it would be deleted (would_delete), a container of Kubernetes, or something is being done to it"
// @Failure     429 {object} errorJSON "rate limited"
// @Failure     502 {object} errorJSON "the runtime refused, or sys-process is missing (plugin_not_installed)"
// @Failure     504 {object} errorJSON "not done after 2 minutes"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/containers/{cid}/stop [post]
func (h *HostsHandler) StopContainer(c *gin.Context) {
	h.containerAction(c, h.ops.StopContainer)
}

// RestartContainer handles POST /projects/:pid/hosts/:hid/containers/:cid/restart.
//
// @Summary     Restart a container
// @Description Restarts a container of Docker or Podman and collects the host's containers again.
// @Description What depends on it is not restarted. Needs hosts:exec. Rate limited.
// @ID          restart_container
// @Tags        inventory
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Param       cid path string true "Full ID of a container of the host's inventory"
// @Success     200 {object} operations.ContainerActionResult
// @Failure     400 {object} errorJSON "invalid id"
// @Failure     403 {object} deniedJSON "missing hosts:exec"
// @Failure     404 {object} errorJSON "no such host or container, or the host is offline"
// @Failure     409 {object} errorJSON "a container of Kubernetes"
// @Failure     429 {object} errorJSON "rate limited"
// @Failure     502 {object} errorJSON "the runtime refused, or sys-process is missing (plugin_not_installed)"
// @Failure     504 {object} errorJSON "not done after 2 minutes"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/containers/{cid}/restart [post]
func (h *HostsHandler) RestartContainer(c *gin.Context) {
	h.containerAction(c, h.ops.RestartContainer)
}

func (h *HostsHandler) containerAction(c *gin.Context, op *operations.Op[operations.ContainerActionRequest, operations.ContainerActionResult]) {
	res, err := op.Do(c.Request.Context(), restCaller(c), &operations.ContainerActionRequest{
		HostTarget: restHostTarget(c), Container: c.Param("cid"), Delete: c.Query("delete") == "true",
	})
	writeInventoryResult(c, res, err)
}

package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
)

// BulkConnectRequest is one address and port to check from many hosts.
type BulkConnectRequest struct {
	AgentIDs []string `json:"agent_ids"`
	// Address is one DNS name or one IP address, without a range.
	Address string `json:"address" example:"db.internal"`
	Port    int    `json:"port" example:"5432"`
	// TLS also does a TLS handshake and reads the certificate.
	TLS            bool `json:"tls,omitempty"`
	MaxConcurrency int  `json:"max_concurrency,omitempty"`
	// Selector is how the caller chose agent_ids, for the activity log.
	Selector string `json:"selector,omitempty"`
}

// v2BulkConnect adapts POST /agents/bulk/connect to the bulk_connect
// operation.
//
// @Summary     Check whether hosts reach an address and port
// @Description Each host looks the name up, connects to every address it leads to (at most
// @Description 8) and, with tls, reads the certificate. It sends no data. The answer is the
// @Description stored bulk task, kind connect_check, at once; the result of each host is in
// @Description connection of /projects/{pid}/bulk_tasks/{id}/hosts. A host has succeeded when
// @Description an application could use the connection. Otherwise its code is name_not_found,
// @Description name_lookup_failed, connection_refused, timeout, unreachable, tls_failed or
// @Description certificate. At most 500 agent_ids, one address and one port. A host takes at
// @Description most 15 seconds. Needs hosts:exec. Rate limited.
// @ID          bulk_connect
// @Tags        bulk-rpc
// @Accept      json
// @Produce     json
// @Param       pid  path string              true "Project ID"
// @Param       body body BulkConnectRequest  true "What to connect to"
// @Success     202 {object} operations.BulkTaskView "the stored task"
// @Failure     400 {object} errorJSON "invalid body, agent_ids (none, or more than 500), address or port"
// @Failure     403 {object} deniedJSON "agent not in project, or missing hosts:exec"
// @Failure     404 {object} errorJSON "no such project"
// @Failure     429 {object} errorJSON "rate limited"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/agents/bulk/connect [post]
func v2BulkConnect(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		var body BulkConnectRequest
		if err := c.ShouldBindJSON(&body); err != nil {
			badRequest(c, "invalid body: %s", err)
			return
		}
		req := &operations.BulkConnectRequest{BulkRequest: bulkTargets(c, body.AgentIDs, body.MaxConcurrency, body.Selector)}
		req.Address, req.Port, req.TLS = body.Address, body.Port, body.TLS
		task, err := ops.BulkConnect.Do(c.Request.Context(), restCaller(c), req)
		if err != nil {
			writeError(c, err)
			return
		}
		c.JSON(http.StatusAccepted, task)
	}
}

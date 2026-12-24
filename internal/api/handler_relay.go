package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/settings"
)

type relayHandler struct{ ops *operations.Service }

type relayPolicyRequest struct {
	Enabled *bool `json:"enabled"`
}

type hostRelayRequest struct {
	// Never: the host carries nobody.
	Never *bool `json:"never"`
}

// policy handles GET /projects/:pid/relay_policy.
//
// @Summary     Whether hosts of a project reach the server through others
// @Description Needs projects:read. It works only while the server's switch is on too.
// @ID          get_relay_policy
// @Tags        projects
// @Produce     json
// @Param       pid path string true "Project id"
// @Success     200 {object} operations.RelayPolicy
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/relay_policy [get]
func (h *relayHandler) policy(c *gin.Context) {
	res, err := h.ops.GetRelayPolicy.Do(c.Request.Context(), restCaller(c), &operations.ProjectRequest{Project: c.Param("pid")})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

// setPolicy handles PUT /projects/:pid/relay_policy.
//
// @Summary     Let hosts of a project reach the server through others
// @Description Switching it off cuts off the hosts that need others. Needs projects:settings.
// @ID          set_relay_policy
// @Tags        projects
// @Accept      json
// @Produce     json
// @Param       pid  path string             true "Project id"
// @Param       body body relayPolicyRequest true "The switch"
// @Success     200 {object} operations.RelayPolicy
// @Failure     400 {object} errorJSON "no switch in the body"
// @Failure     403 {object} deniedJSON "missing projects:settings"
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/relay_policy [put]
func (h *relayHandler) setPolicy(c *gin.Context) {
	req := relayPolicyRequest{}
	op := &operations.SetRelayPolicyRequest{Project: c.Param("pid")}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeUnparsed(c, h.ops.SetRelayPolicy.Check(c.Request.Context(), restCaller(c), op), "%s", err)
		return
	}
	op.Enabled = req.Enabled
	res, err := h.ops.SetRelayPolicy.Do(c.Request.Context(), restCaller(c), op)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

// setHost handles PUT /projects/:pid/hosts/:hid/relay.
//
// @Summary     Say whether a host carries the connections of others
// @Description A host marked with never carries nobody, whatever the project says. It may
// @Description still reach the server through others. Needs projects:settings.
// @ID          set_host_relay
// @Tags        hosts
// @Accept      json
// @Param       pid  path string           true "Project id"
// @Param       hid  path string           true "Host id"
// @Param       body body hostRelayRequest true "The mark"
// @Success     204 "stored"
// @Failure     400 {object} errorJSON "no mark in the body"
// @Failure     403 {object} deniedJSON "missing projects:settings"
// @Failure     404 {object} errorJSON "no such host"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/relay [put]
func (h *relayHandler) setHost(c *gin.Context) {
	req := hostRelayRequest{}
	op := &operations.SetHostRelayRequest{HostTarget: restHostTarget(c)}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeUnparsed(c, h.ops.SetHostRelay.Check(c.Request.Context(), restCaller(c), op), "%s", err)
		return
	}
	op.Never = req.Never
	if _, err := h.ops.SetHostRelay.Do(c.Request.Context(), restCaller(c), op); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// RegisterV1RelayRoutes mounts the switches for hosts that reach the server
// through other hosts (#595).
func RegisterV1RelayRoutes(engine *gin.Engine, rbac *RBAC, reg *settings.Registry) {
	h := &relayHandler{ops: operations.New(operations.Deps{DB: rbac.storage, Limiter: rbac.RPCThrottle(), Settings: reg})}
	grp := engine.Group("/api/v1/projects/:pid", rbac.RequireAuth())
	grp.GET("/relay_policy", h.policy)
	grp.PUT("/relay_policy", h.setPolicy)
	grp.PUT("/hosts/:hid/relay", h.setHost)
}

package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
)

// The host control proof (a token the sys-home-proof plugin writes
// into the agent user's home) is served by the get_control_proof and
// rotate_control_proof operations; the agent link writes it after
// every connect through operations.HostHooks.

// System plugins the server calls on a host after its agent connects.
// plugin_sync.go keeps them installed.
const (
	SysHomeProofPluginID  = operations.SysHomeProofPluginID
	SysCronRebootPluginID = operations.SysCronRebootPluginID
)

// hostControlProofResponse is the HTTP shape for GET and rotate.
type hostControlProofResponse struct {
	HostID        string `json:"host_id"`
	ProjectID     string `json:"project_id"`
	Token         string `json:"token"`
	Path          string `json:"path"`
	IssuedAt      string `json:"issued_at"`
	WrittenAt     string `json:"written_at"`
	LastError     string `json:"last_error"`
	UpdatedAtUnix int64  `json:"updated_at_unix"`
}

func controlProofResponse(host *storage.Host, proof *storage.HostControlProof) hostControlProofResponse {
	out := hostControlProofResponse{HostID: host.ID, ProjectID: host.ProjectID}
	if proof == nil {
		return out
	}
	out.Token = proof.Token
	out.Path = proof.Path
	out.IssuedAt = proof.IssuedAt
	out.WrittenAt = proof.WrittenAt
	out.LastError = proof.LastError
	out.UpdatedAtUnix = proof.UpdatedAtUnix
	return out
}

// GetHostControlProof handles GET /projects/:pid/hosts/:hid/control-proof.
//
// @Summary     Get the control proof of a host
// @Description A token the server writes to a file on the host, so that somebody on the
// @Description host can check which server controls it. Needs hosts:read.
// @ID          get_control_proof
// @Tags        hosts
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Success     200 {object} hostControlProofResponse
// @Failure     403 {object} deniedJSON "missing hosts:read"
// @Failure     404 {object} errorJSON "no such project or host"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/control-proof [get]
func (h *HostsHandler) GetHostControlProof(c *gin.Context) {
	h.controlProof(c, h.ops.GetControlProof)
}

// RotateHostControlProof handles
// POST /projects/:pid/hosts/:hid/control-proof/rotate. It always
// persists the new token; when an agent is connected it also attempts
// an immediate write and returns the resulting state (including
// last_error if that write failed).
//
// @Summary     Make a new control proof
// @Description Saves a new token. If the agent is connected it is written at once;
// @Description last_error says why that failed. Needs hosts:exec.
// @ID          rotate_control_proof
// @Tags        hosts
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Success     200 {object} hostControlProofResponse
// @Failure     403 {object} deniedJSON "missing hosts:exec"
// @Failure     404 {object} errorJSON "no such project or host"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/control-proof/rotate [post]
func (h *HostsHandler) RotateHostControlProof(c *gin.Context) {
	h.controlProof(c, h.ops.RotateControlProof)
}

func (h *HostsHandler) controlProof(c *gin.Context, op *operations.Op[operations.GetHostRequest, operations.ControlProofResult]) {
	res, err := op.Do(c.Request.Context(), restCaller(c), &operations.GetHostRequest{HostTarget: restHostTarget(c)})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, controlProofResponse(res.Host, res.Proof))
}

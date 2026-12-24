package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
)

// SSHKeysAdd is the body of adding SSH keys to hosts.
type SSHKeysAdd struct {
	AgentIDs []string `json:"agent_ids"`
	// User is the account that the keys let in. It must exist on each host.
	User string `json:"user" example:"deploy"`
	// Keys are lines of .pub files, without options. At most 20.
	Keys []string `json:"keys" example:"ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIJHIZCySbVkvz7WepTJAUSURwAQWdltwis1Rns+UyYG4 wei@thinkpad"`
	// Selector is how the hosts were chosen, such as "tag:env=prod". It is
	// recorded only.
	Selector string `json:"selector,omitempty"`
}

// SSHKeysRemove is the body of removing SSH keys from hosts.
type SSHKeysRemove struct {
	AgentIDs []string `json:"agent_ids"`
	// Fingerprints are the SHA256 fingerprints of the keys. At most 20.
	Fingerprints []string `json:"fingerprints" example:"SHA256:dWKmZXx5DJBFBIxeiK1/BrW2E4wfewN5EqOvoJDb0X0"`
	// LastWayIn removes the keys also where nobody can sign in by SSH
	// afterwards. Without it such a host stays as it is, with the code
	// needs_approval.
	LastWayIn bool   `json:"last_way_in,omitempty"`
	Selector  string `json:"selector,omitempty"`
}

func registerV1SSHKeyRoutes(engine *gin.Engine, ops *operations.Service, rbac *RBAC) {
	g := engine.Group("/api/v1/projects/:pid/ssh_keys", rbac.RequireAuth())
	g.POST("/add", addSSHKeys(ops))
	g.POST("/remove", removeSSHKeys(ops))
	engine.POST("/api/v1/projects/:pid/bulk_tasks/:id/restore", rbac.RequireAuth(), restoreSSHKeys(ops))
}

// addSSHKeys lets keys sign in on hosts.
//
// @Summary     Add SSH keys on hosts
// @Description Adds public keys to the first authorized keys file of one user on each host. A key that
// @Description is there already stays as it is. Linux hosts whose agent runs as root. The answer is a
// @Description bulk task of kind ssh_key_add: its hosts say which file was changed. Needs hosts:exec.
// @ID          add_ssh_keys
// @Tags        ssh-keys
// @Accept      json
// @Produce     json
// @Param       pid  path string     true "Project ID"
// @Param       body body SSHKeysAdd true "the keys, the user and the hosts"
// @Success     202 {object} operations.BulkTaskView
// @Failure     400 {object} errorJSON "invalid body, a private, weak or unreadable key, no host or more than 500"
// @Failure     403 {object} deniedJSON
// @Failure     429 {object} errorJSON "rate limited"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/ssh_keys/add [post]
func addSSHKeys(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		var body SSHKeysAdd
		if err := c.ShouldBindJSON(&body); err != nil {
			badRequest(c, "invalid json: %v", err)
			return
		}
		res, err := ops.AddSSHKeys.Do(c.Request.Context(), restCaller(c), &operations.AddSSHKeysRequest{
			BulkRequest: bulkTargets(c, body.AgentIDs, 0, body.Selector), User: body.User, Keys: body.Keys,
		})
		writeOpResult(c, http.StatusAccepted, res, err)
	}
}

// removeSSHKeys removes keys from every account of hosts.
//
// @Summary     Remove SSH keys from hosts
// @Description Removes every copy of the keys from the authorized keys files that sshd reads, for all
// @Description accounts of each host. The old file stays beside the new one. A host where nobody could
// @Description sign in by SSH afterwards stays as it is, with the code needs_approval; last_way_in
// @Description removes them there too. Open sessions are not ended. The answer is a bulk task of kind
// @Description ssh_key_remove. Needs hosts:exec.
// @ID          remove_ssh_keys
// @Tags        ssh-keys
// @Accept      json
// @Produce     json
// @Param       pid  path string        true "Project ID"
// @Param       body body SSHKeysRemove true "the keys and the hosts"
// @Success     202 {object} operations.BulkTaskView
// @Failure     400 {object} errorJSON "invalid body, not a fingerprint, no host or more than 500"
// @Failure     403 {object} deniedJSON
// @Failure     429 {object} errorJSON "rate limited"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/ssh_keys/remove [post]
func removeSSHKeys(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		var body SSHKeysRemove
		if err := c.ShouldBindJSON(&body); err != nil {
			badRequest(c, "invalid json: %v", err)
			return
		}
		res, err := ops.RemoveSSHKeys.Do(c.Request.Context(), restCaller(c), &operations.RemoveSSHKeysRequest{
			BulkRequest: bulkTargets(c, body.AgentIDs, 0, body.Selector), Fingerprints: body.Fingerprints, LastWayIn: body.LastWayIn,
		})
		writeOpResult(c, http.StatusAccepted, res, err)
	}
}

// restoreSSHKeys undoes a task that added or removed SSH keys.
//
// @Summary     Restore SSH keys
// @Description Puts the old files of a task of kind ssh_key_add or ssh_key_remove back. A file that was
// @Description changed since stays as it is, with the code changed_since. The answer is a bulk task of
// @Description kind ssh_key_restore. Needs hosts:exec.
// @ID          restore_ssh_keys
// @Tags        ssh-keys
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       id  path string true "ID of the bulk task to undo"
// @Success     202 {object} operations.BulkTaskView
// @Failure     400 {object} errorJSON "the task did not change SSH keys"
// @Failure     403 {object} deniedJSON
// @Failure     404 {object} errorJSON "no such task"
// @Failure     409 {object} errorJSON "the task still runs, or replaced no file"
// @Failure     429 {object} errorJSON "rate limited"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/bulk_tasks/{id}/restore [post]
func restoreSSHKeys(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		res, err := ops.RestoreSSHKeys.Do(c.Request.Context(), restCaller(c), &operations.RestoreSSHKeysRequest{BulkTaskRequest: bulkTaskTarget(c)})
		writeOpResult(c, http.StatusAccepted, res, err)
	}
}

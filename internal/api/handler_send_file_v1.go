package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
)

// FileSend is the body of sending a file to hosts.
type FileSend struct {
	AgentIDs []string `json:"agent_ids"`
	// FileID is the id that the server gave the file (files_hold).
	FileID string `json:"file_id" example:"7f3c1f4e-2d0b-4a52-9a39-0f1f8a3f6a11"`
	// Name is what the file is called where it comes from. It is shown only.
	Name string `json:"name" example:"nginx.conf"`
	// Path is the full path of the file on the hosts. Its folder must exist.
	Path string `json:"path" example:"/etc/nginx/nginx.conf"`
	// Owner is a user or user:group. Without it the owner stays; a new file is
	// that of the agent, root.
	Owner string `json:"owner,omitempty" example:"root:www-data"`
	// Mode is three octal digits. Without it the mode stays; a new file gets 0644.
	Mode string `json:"mode,omitempty" example:"0640"`
	// Selector is how the hosts were chosen, such as "tag:env=prod". It is
	// recorded only.
	Selector string `json:"selector,omitempty"`
}

func registerV1SendFileRoutes(engine *gin.Engine, ops *operations.Service, rbac *RBAC) {
	g := engine.Group("/api/v1/projects/:pid/files", rbac.RequireAuth())
	g.POST("/held", holdFile(ops))
	g.POST("/send", sendFileToHosts(ops))
}

// holdFile keeps a file on the server, to send it to hosts.
//
// @Summary     Give the server a file to send
// @Description Keeps the body, encrypted, so that files_send can write it to many hosts. At most 64 MiB,
// @Description or less if the server allows less for uploads. A file that no task takes is deleted after
// @Description an hour, the file of a task 7 days after the end of the last task that sent it. Only who
// @Description gave a file can send it. Needs files:write.
// @ID          files_hold
// @Tags        files
// @Accept      octet-stream
// @Produce     json
// @Param       pid  path string true "Project ID"
// @Param       body body []byte true "the file"
// @Success     201 {object} operations.HeldFile
// @Failure     400 {object} errorJSON "the body ended early"
// @Failure     403 {object} deniedJSON
// @Failure     404 {object} errorJSON "project not found"
// @Failure     409 {object} errorJSON "the project keeps too many files already"
// @Failure     413 {object} errorJSON "the file is too large"
// @Failure     429 {object} errorJSON "rate limited"
// @Failure     503 {object} errorJSON "the server has nowhere to keep files"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/files/held [post]
func holdFile(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		res, err := ops.HoldFile.Do(c.Request.Context(), restCaller(c), &operations.HoldFileRequest{Project: c.Param("pid"), Body: newUploadBody(c), Size: c.Request.ContentLength})
		if err != nil {
			writeCutError(c, err)
			return
		}
		c.JSON(http.StatusCreated, res)
	}
}

// sendFileToHosts writes a file to many hosts.
//
// @Summary     Send a file to hosts
// @Description Writes a file that files_hold keeps to the same path on each host, five hosts at a time.
// @Description A link stays, the file behind it is replaced. The old file stays beside it, in the folder
// @Description .platypus; bulk_task_restore puts it back. A host that has the same file already is not
// @Description changed. After the first failure no other host is begun. Linux hosts only. The answer is a
// @Description bulk task of kind file_send: its hosts say what was done. Needs files:write.
// @ID          files_send
// @Tags        files
// @Accept      json
// @Produce     json
// @Param       pid  path string   true "Project ID"
// @Param       body body FileSend true "the file, its path and the hosts"
// @Success     202 {object} operations.BulkTaskView
// @Failure     400 {object} errorJSON "invalid body, path, owner or mode, no host or more than 500"
// @Failure     403 {object} deniedJSON
// @Failure     409 {object} errorJSON "the server no longer keeps the file"
// @Failure     429 {object} errorJSON "rate limited"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/files/send [post]
func sendFileToHosts(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		var body FileSend
		if err := c.ShouldBindJSON(&body); err != nil {
			badRequest(c, "invalid json: %v", err)
			return
		}
		res, err := ops.SendFile.Do(c.Request.Context(), restCaller(c), &operations.SendFileRequest{
			BulkRequest: bulkTargets(c, body.AgentIDs, 0, body.Selector),
			FileID:      body.FileID, Name: body.Name, Path: body.Path, Owner: body.Owner, Mode: body.Mode,
		})
		writeOpResult(c, http.StatusAccepted, res, err)
	}
}

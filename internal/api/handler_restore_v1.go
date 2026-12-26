package api

import (
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/backup"
	"github.com/WangYihang/Platypus/internal/operations"
)

// RegisterV1RestoreRoutes mounts restoring a backup on a server without
// accounts. The bootstrap secret of auth starts it; the key of the upload does
// the rest.
func RegisterV1RestoreRoutes(engine *gin.Engine, auth *AuthHandler) {
	h := &restoreHandler{ops: auth.ops}
	grp := engine.Group("/api/v1/setup/restore")
	grp.POST("", h.Start)
	grp.GET("", h.Get)
	grp.DELETE("", h.Cancel)
	grp.PUT("/part", h.Part)
	grp.POST("/unlock", h.Unlock)
	grp.POST("/confirm", h.Confirm)
}

type restoreHandler struct{ ops *operations.Service }

type startRestoreRequest struct {
	Secret string `json:"secret" binding:"required"`
	// Size of the file in bytes.
	Size int64 `json:"size" binding:"required"`
}

type restoreKeyJSON struct {
	// Key goes with every other request about this upload, as the bearer token.
	Key string `json:"key"`
	// PartSize is how much of the file goes into one request.
	PartSize int64 `json:"part_size"`
}

type unlockRestoreRequest struct {
	// Password of the backup, empty for one without.
	Password string `json:"password"`
}

type restoreJSON struct {
	State    string `json:"state" enums:"uploading,checking,ready,restoring,failed"`
	Size     int64  `json:"size"`
	Received int64  `json:"received"`
	// About is null until the password was right.
	About *restoreAboutJSON `json:"about" extensions:"x-nullable"`
	// Problem says what is wrong. After wrong_password the state stays, and
	// another password can be tried.
	Problem string `json:"problem,omitempty" enums:"wrong_password,not_a_backup,damaged,newer_version,other_edition,other_key,no_keys,postgres,no_accounts,no_space,failed"`
	Error   string `json:"error,omitempty"`
}

type restoreAboutJSON struct {
	Version string    `json:"version"`
	At      time.Time `json:"at"`
	// Hosts and Users are 0 until the state is ready.
	Hosts int `json:"hosts"`
	Users int `json:"users"`
}

func writeRestore(c *gin.Context, st *backup.IncomingStatus, err error) {
	if err != nil {
		writeError(c, err)
		return
	}
	out := restoreJSON{State: string(st.State), Size: st.Size, Received: st.Received, Problem: string(st.Problem), Error: st.Err}
	if a := st.About; a != nil {
		out.About = &restoreAboutJSON{Version: a.Version, At: a.At, Hosts: st.Hosts, Users: st.Users}
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, out)
}

func restoreKey(c *gin.Context) *operations.RestoreRequest {
	key, _ := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
	return &operations.RestoreRequest{Key: key}
}

// Start begins the upload of a backup.
//
// @Summary     Start to restore a backup on a new server
// @Description Only while the server has no account, with its bootstrap secret, and only with
// @Description SQLite. It takes the place of an upload that was started before.
// @ID          start_restore
// @x-web-ui    true
// @Tags        auth
// @Accept      json
// @Produce     json
// @Param       body body startRestoreRequest true "The bootstrap secret and the size of the file"
// @Success     200 {object} restoreKeyJSON
// @Failure     400 {object} errorJSON "no secret or an empty file"
// @Failure     401 {object} errorJSON "wrong secret"
// @Failure     409 {object} errorJSON "the server has an account, uses PostgreSQL, or is restoring a backup"
// @Failure     507 {object} errorJSON "the disk has no room for it"
// @Failure     429 {object} errorJSON "too many refused attempts; Retry-After says how long to wait"
// @Router      /api/v1/setup/restore [post]
func (h *restoreHandler) Start(c *gin.Context) {
	var body startRestoreRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		badRequest(c, "secret and size are needed")
		return
	}
	k, err := h.ops.StartRestore.Do(c.Request.Context(), publicCaller(c), &operations.StartRestoreRequest{Secret: body.Secret, Size: body.Size})
	if err != nil {
		writeError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, restoreKeyJSON{Key: k.Key, PartSize: backup.PartSize})
}

// Get says how far a restore is.
//
// @Summary     Get how far the restore of a backup is
// @Description Takes the key of start_restore as the bearer token.
// @ID          get_restore
// @x-web-ui    true
// @Tags        auth
// @Produce     json
// @Success     200 {object} restoreJSON
// @Failure     404 {object} errorJSON "the upload has ended"
// @Failure     409 {object} errorJSON "the server has an account"
// @Failure     429 {object} errorJSON "too many refused attempts; Retry-After says how long to wait"
// @Router      /api/v1/setup/restore [get]
func (h *restoreHandler) Get(c *gin.Context) {
	st, err := h.ops.GetRestore.Do(c.Request.Context(), publicCaller(c), restoreKey(c))
	writeRestore(c, st, err)
}

// Part takes the next part of the file.
//
// @Summary     Upload the next part of a backup
// @Description Every part but the last has part_size bytes. After a break, received of
// @Description get_restore says where to go on. Takes the key of start_restore as the bearer
// @Description token.
// @ID          upload_restore_part
// @x-web-ui    true
// @Tags        auth
// @Accept      application/octet-stream
// @Produce     json
// @Param       offset query int    true "Where the part starts"
// @Param       body   body  string true "The bytes"
// @Success     200 {object} restoreJSON
// @Failure     400 {object} errorJSON "no offset"
// @Failure     404 {object} errorJSON "the upload has ended"
// @Failure     409 {object} errorJSON "another part is next (upload_position), or the server has an account"
// @Failure     507 {object} errorJSON "the disk is full"
// @Failure     429 {object} errorJSON "too many refused attempts; Retry-After says how long to wait"
// @Router      /api/v1/setup/restore/part [put]
func (h *restoreHandler) Part(c *gin.Context) {
	offset, err := strconv.ParseInt(c.Query("offset"), 10, 64)
	if err != nil {
		badRequest(c, "offset must be a number")
		return
	}
	ctx, key := c.Request.Context(), restoreKey(c)
	// Nobody else may fill the memory.
	if _, err := h.ops.GetRestore.Do(ctx, publicCaller(c), key); err != nil {
		writeError(c, err)
		return
	}
	data, err := io.ReadAll(c.Request.Body)
	if err != nil {
		badRequest(c, "the part broke off")
		return
	}
	st, err := h.ops.UploadRestorePart.Do(ctx, publicCaller(c), &operations.RestorePartRequest{Key: key.Key, Offset: offset, Data: data})
	writeRestore(c, st, err)
}

// Unlock tries the password of the backup.
//
// @Summary     Give the password of an uploaded backup
// @Description After the first part, so that a wrong password or a backup that this server
// @Description cannot restore is known before the rest is sent: see problem of the answer.
// @Description Takes the key of start_restore as the bearer token.
// @ID          unlock_restore
// @x-web-ui    true
// @Tags        auth
// @Accept      json
// @Produce     json
// @Param       body body unlockRestoreRequest true "The password of the backup"
// @Success     200 {object} restoreJSON
// @Failure     400 {object} errorJSON "not JSON"
// @Failure     404 {object} errorJSON "the upload has ended"
// @Failure     409 {object} errorJSON "the first part is missing, the password is known, or the server has an account"
// @Failure     429 {object} errorJSON "too many refused attempts; Retry-After says how long to wait"
// @Router      /api/v1/setup/restore/unlock [post]
func (h *restoreHandler) Unlock(c *gin.Context) {
	var body unlockRestoreRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		badRequest(c, "password is needed")
		return
	}
	st, err := h.ops.UnlockRestore.Do(c.Request.Context(), publicCaller(c), &operations.UnlockRestoreRequest{Key: restoreKey(c).Key, Password: body.Password})
	writeRestore(c, st, err)
}

// Confirm replaces the server with the backup.
//
// @Summary     Restore the uploaded backup and start the server again
// @Description Only once the state is ready. The server answers, stops, and starts with the
// @Description data of the backup; what it had is moved into a folder. If that fails, it starts
// @Description as it was, and get_restore says why. Takes the key of start_restore as the bearer
// @Description token.
// @ID          confirm_restore
// @x-web-ui    true
// @Tags        auth
// @Produce     json
// @Success     200 {object} restoreJSON
// @Failure     404 {object} errorJSON "the upload has ended"
// @Failure     409 {object} errorJSON "the backup is not ready, or the server has an account"
// @Failure     429 {object} errorJSON "too many refused attempts; Retry-After says how long to wait"
// @Router      /api/v1/setup/restore/confirm [post]
func (h *restoreHandler) Confirm(c *gin.Context) {
	st, err := h.ops.ConfirmRestore.Do(c.Request.Context(), publicCaller(c), restoreKey(c))
	writeRestore(c, st, err)
}

// Cancel deletes the upload.
//
// @Summary     Cancel the restore of a backup
// @Description Takes the key of start_restore as the bearer token.
// @ID          cancel_restore
// @x-web-ui    true
// @Tags        auth
// @Produce     json
// @Success     204
// @Failure     404 {object} errorJSON "the upload has ended"
// @Failure     409 {object} errorJSON "the server restores it already"
// @Failure     429 {object} errorJSON "too many refused attempts; Retry-After says how long to wait"
// @Router      /api/v1/setup/restore [delete]
func (h *restoreHandler) Cancel(c *gin.Context) {
	_, err := h.ops.CancelRestore.Do(c.Request.Context(), publicCaller(c), restoreKey(c))
	writeDone(c, err)
}

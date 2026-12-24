package api

import (
	"context"
	"io"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/backup"
	"github.com/WangYihang/Platypus/internal/operations"
)

// ServerBackupsHandler makes backups of the server from the web UI and hands
// them out.
type ServerBackupsHandler struct {
	ops *operations.Service
}

// RegisterV1ServerBackupRoutes mounts the backups of the web UI. passwords is
// the throttle that a change of the password uses too.
func RegisterV1ServerBackupRoutes(engine *gin.Engine, backups *operations.ServerBackups, passwords operations.LoginThrottle, rbac *RBAC) {
	h := &ServerBackupsHandler{ops: operations.New(operations.Deps{
		DB: rbac.storage, Backups: backups, PasswordThrottle: passwords,
		Refresh: refreshPrincipal(rbac.verifier), AccessRecheck: rbac.accessRecheck,
	})}
	grp := engine.Group("/api/v1/admin/backup/file", rbac.RequireAuth())
	grp.GET("", h.Get)
	grp.POST("", h.Start)
	grp.DELETE("", h.Delete)
	grp.POST("/link", h.Link)
	engine.GET("/api/v1/admin/backup/download/:key", h.Download)
}

// backupFileJSON is the backup that the server makes or keeps.
type backupFileJSON struct {
	// Supported is false with PostgreSQL, which pg_dump backs up.
	Supported bool `json:"supported"`
	// MinPassword is how many characters the password of a backup needs.
	MinPassword int `json:"min_password"`
	// KeepHours is how long the server keeps the file.
	KeepHours int            `json:"keep_hours"`
	Job       *backupJobJSON `json:"job" extensions:"x-nullable"`
}

type backupJobJSON struct {
	State string `json:"state" enums:"running,done,failed,interrupted"`
	// Username is who started it.
	Username   string    `json:"username"`
	Recordings bool      `json:"recordings"`
	StartedAt  time.Time `json:"started_at"`
	// Packed of Total bytes are in the file; 0 while the database is copied.
	Packed int64 `json:"packed"`
	Total  int64 `json:"total"`
	// EndedAt and ExpiresAt are null while it runs. The server forgets it at
	// ExpiresAt.
	EndedAt   *time.Time `json:"ended_at" extensions:"x-nullable"`
	ExpiresAt *time.Time `json:"expires_at" extensions:"x-nullable"`
	// Bytes is the size of the file, once it is done.
	Bytes int64 `json:"bytes"`
	// Error says why it failed; NoSpace that the disk was full.
	Error   string `json:"error,omitempty"`
	NoSpace bool   `json:"no_space"`
}

type startBackupRequest struct {
	// AccountPassword is that of the caller.
	AccountPassword string `json:"account_password" binding:"required"`
	// Password encrypts the backup. The server does not keep it.
	Password   string `json:"password" binding:"required" minLength:"12"`
	Recordings bool   `json:"recordings,omitempty"`
}

type linkBackupRequest struct {
	AccountPassword string `json:"account_password" binding:"required"`
}

type backupLinkJSON struct {
	// Path downloads the file, without a token, as long as the session that
	// asked for it lasts and it is used every five minutes.
	Path string `json:"path"`
}

func backupFile(b *operations.BackupJob) backupFileJSON {
	out := backupFileJSON{Supported: b.Supported, MinPassword: backup.MinPassword, KeepHours: int(backup.KeepFor.Hours())}
	j := b.Job
	if j == nil {
		return out
	}
	out.Job = &backupJobJSON{
		State: string(j.State), Username: j.Username, Recordings: j.Recordings, StartedAt: j.StartedAt,
		Packed: j.Packed, Total: j.Total, Bytes: j.Bytes, Error: j.Err, NoSpace: j.NoSpace,
	}
	if j.State != backup.JobRunning {
		expires := j.ExpiresAt()
		out.Job.EndedAt, out.Job.ExpiresAt = &j.EndedAt, &expires
	}
	return out
}

// Get answers with the backup that is made or kept.
//
// @Summary     Get the backup that the server makes or keeps
// @Description One made from the web UI: its progress, or until when its file can be
// @Description downloaded. Needs a browser session of a full administrator.
// @ID          get_backup_job
// @x-web-ui    true
// @Tags        settings
// @Produce     json
// @Success     200 {object} backupFileJSON
// @Failure     403 {object} deniedJSON "an access token (session_required), or not a full administrator"
// @Security    BearerAuth
// @Router      /api/v1/admin/backup/file [get]
func (h *ServerBackupsHandler) Get(c *gin.Context) {
	b, err := h.ops.GetBackupJob.Do(c.Request.Context(), restCaller(c), &operations.BackupJobRequest{})
	if err != nil {
		writeError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, backupFile(b))
}

// Start makes a backup in the background.
//
// @Summary     Back up the server in the background
// @Description One at a time, only with SQLite. It replaces the file of the one before. Needs
// @Description a browser session of a full administrator, and the password of the account.
// @ID          start_backup
// @x-web-ui    true
// @Tags        settings
// @Accept      json
// @Produce     json
// @Param       body body startBackupRequest true "The two passwords"
// @Success     202 {object} backupFileJSON
// @Failure     400 {object} errorJSON "the password of the backup is too short"
// @Failure     403 {object} deniedJSON "wrong password of the account, an access token (session_required), or not a full administrator"
// @Failure     409 {object} errorJSON "one is being made (already_running), or the database is PostgreSQL"
// @Failure     429 {object} errorJSON "too many wrong passwords"
// @Failure     507 {object} errorJSON "the disk has no room for it"
// @Security    BearerAuth
// @Router      /api/v1/admin/backup/file [post]
func (h *ServerBackupsHandler) Start(c *gin.Context) {
	var body startBackupRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		writeUnparsed(c, h.ops.StartBackup.Check(c.Request.Context(), restCaller(c), nil), "account_password and password are needed")
		return
	}
	b, err := h.ops.StartBackup.Do(c.Request.Context(), restCaller(c), &operations.StartBackupRequest{
		AccountPassword: body.AccountPassword, Password: body.Password, Recordings: body.Recordings,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusAccepted, backupFile(b))
}

// Delete stops the backup that is made, or deletes its file.
//
// @Summary     Stop or delete the backup on the server
// @Description Needs a browser session of a full administrator.
// @ID          delete_backup
// @x-web-ui    true
// @Tags        settings
// @Produce     json
// @Success     204
// @Failure     403 {object} deniedJSON "an access token (session_required), or not a full administrator"
// @Failure     404 {object} errorJSON "there is none"
// @Security    BearerAuth
// @Router      /api/v1/admin/backup/file [delete]
func (h *ServerBackupsHandler) Delete(c *gin.Context) {
	_, err := h.ops.DeleteBackup.Do(c.Request.Context(), restCaller(c), &operations.BackupJobRequest{})
	writeDone(c, err)
}

// Link makes the address that a browser downloads the backup from.
//
// @Summary     Get a link to download the backup
// @Description It ends with the session, and five minutes after it was last used. Needs a
// @Description browser session of a full administrator, and the password of the account.
// @ID          link_backup
// @x-web-ui    true
// @Tags        settings
// @Accept      json
// @Produce     json
// @Param       body body linkBackupRequest true "The password of the account"
// @Success     200 {object} backupLinkJSON
// @Failure     400 {object} errorJSON "no password"
// @Failure     403 {object} deniedJSON "wrong password of the account, an access token (session_required), or not a full administrator"
// @Failure     404 {object} errorJSON "there is no finished backup"
// @Failure     429 {object} errorJSON "too many wrong passwords"
// @Security    BearerAuth
// @Router      /api/v1/admin/backup/file/link [post]
func (h *ServerBackupsHandler) Link(c *gin.Context) {
	var body linkBackupRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		writeUnparsed(c, h.ops.LinkBackup.Check(c.Request.Context(), restCaller(c), nil), "account_password is needed")
		return
	}
	l, err := h.ops.LinkBackup.Do(c.Request.Context(), restCaller(c), &operations.LinkBackupRequest{AccountPassword: body.AccountPassword})
	if err != nil {
		writeError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, backupLinkJSON{Path: "/api/v1/admin/backup/download/" + l.Key})
}

// Download sends the file to whoever has the link.
//
// @Summary     Download the backup with a link
// @Description Takes a Range header, so a browser can go on with a download that broke off.
// @Description The link stands for the session that asked for it.
// @ID          open_backup_download
// @x-web-ui    true
// @Tags        settings
// @Produce     application/octet-stream,json
// @Param       key path string true "From link_backup"
// @Success     200 {file} file
// @Success     206 {file} file "the range"
// @Failure     401 {object} errorJSON "the session has ended"
// @Failure     403 {object} deniedJSON "no longer a full administrator"
// @Failure     404 {object} errorJSON "the link or the backup is gone"
// @Failure     416 {object} errorJSON "the range is not in the file"
// @Router      /api/v1/admin/backup/download/{key} [get]
func (h *ServerBackupsHandler) Download(c *gin.Context) {
	ctx, key := c.Request.Context(), c.Param("key")
	caller, err := h.ops.BackupLinkCaller(ctx, key, publicCaller(c))
	if err != nil {
		writeError(c, err)
		return
	}
	d, err := h.ops.OpenBackupDownload.Do(ctx, caller, &operations.BackupDownloadRequest{Key: key})
	if err != nil {
		writeError(c, err)
		return
	}
	watched, stop := d.WatchAccess(ctx)
	defer stop()
	body := &watchedFile{ReadSeeker: d.File, ctx: watched}
	c.Header("Content-Type", "application/octet-stream")
	c.Header("Content-Disposition", fileAttachment(d.Filename()))
	c.Header("Cache-Control", "no-store")
	c.Header("ETag", `"`+d.Job.ID+`"`)
	http.ServeContent(c.Writer, c.Request, "", d.Job.EndedAt, body)
	if watched.Err() != nil {
		breakResponse(c)
	}
	// What was read and not written broke off.
	d.Finish(body.from, min(body.pos, body.from+int64(max(c.Writer.Size(), 0))))
}

// watchedFile reads until ctx ends.
type watchedFile struct {
	io.ReadSeeker
	ctx context.Context
	// from is where the last Seek went, and pos where the reading is now.
	from, pos int64
}

func (f *watchedFile) Read(p []byte) (int, error) {
	if err := f.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := f.ReadSeeker.Read(p)
	f.pos += int64(n)
	return n, err
}

func (f *watchedFile) Seek(offset int64, whence int) (int64, error) {
	pos, err := f.ReadSeeker.Seek(offset, whence)
	f.from, f.pos = pos, pos
	return pos, err
}

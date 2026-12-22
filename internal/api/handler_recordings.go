package api

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/recording"
)

// RecordingsHandler exposes the per-project terminal recording APIs.
// Each route is a thin adapter over an operation (internal/operations)
// that authorizes the caller, checks the recording belongs to :pid
// and reads or changes it. The cast files live in the object store
// (recMgr.Store()); the DB row carries summary metadata (size,
// duration, status) that the UI list page uses to render cards
// without touching the store.
type RecordingsHandler struct {
	recMgr *recording.Manager
	// presignTTL > 0 enables DownloadURL when the store can sign.
	presignTTL time.Duration
	ops        *operations.Service
}

func NewRecordingsHandler(recMgr *recording.Manager) *RecordingsHandler {
	return &RecordingsHandler{recMgr: recMgr}
}

// WithPresignedDownloads enables DownloadURL: presigned object-store
// URLs valid for ttl (0 disables).
func (h *RecordingsHandler) WithPresignedDownloads(ttl time.Duration) *RecordingsHandler {
	h.presignTTL = ttl
	return h
}

// recordingReq names the :id recording of :pid.
func recordingReq(c *gin.Context) operations.RecordingRequest {
	return operations.RecordingRequest{Project: c.Param("pid"), ID: c.Param("id")}
}

// List handles GET /projects/:pid/recordings. Cursor-based pagination:
// pass next_cursor back as ?cursor= to fetch the next page.
//
// Optional query params: ?host_id=, ?user_id=, ?agent_id=, ?status=,
// ?q= (free text), ?sort=started_at|duration|size with ?desc=true
// (newest first without it), ?limit= (default 24, capped at 200).
//
// @Summary     List the recordings of terminals
// @Description total counts all that match. recording_enabled and retention_days tell how
// @Description the server records now. Needs recordings:read.
// @ID          list_recordings
// @Tags        recordings
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       host_id query string false "Only this host"
// @Param       user_id query string false "Only of this user"
// @Param       agent_id query string false "Only this agent"
// @Param       status query string false "Only with this status"
// @Param       q query string false "Text in the title, shell, host or agent"
// @Param       sort query string false "Order by this column (default: newest first)" Enums(started_at, duration, size)
// @Param       desc query bool false "Reverse the order"
// @Param       limit query int false "Page size (default 24, max 200)"
// @Param       cursor query string false "next_cursor of the previous page"
// @Success     200 {object} operations.RecordingPage
// @Failure     400 {object} errorJSON "invalid cursor"
// @Failure     403 {object} deniedJSON "missing recordings:read"
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/recordings [get]
func (h *RecordingsHandler) List(c *gin.Context) {
	res, err := h.ops.ListRecordings.Do(c.Request.Context(), restCaller(c), &operations.ListRecordingsRequest{
		Project: c.Param("pid"),
		HostID:  c.Query("host_id"), UserID: c.Query("user_id"), AgentID: c.Query("agent_id"),
		Status: c.Query("status"), Q: c.Query("q"),
		Limit: c.Query("limit"), Cursor: c.Query("cursor"),
		SortBy: sortBy(c),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	resp := gin.H{
		"items": res.Items, "total": res.Total,
		"recording_enabled": res.RecordingEnabled, "retention_days": res.RetentionDays,
	}
	if res.NextCursor != "" {
		resp["next_cursor"] = res.NextCursor
	}
	c.JSON(http.StatusOK, resp)
}

// Get handles GET /projects/:pid/recordings/:id. Returns the row
// metadata; use Download to stream the actual cast bytes.
//
// @Summary     Get a recording
// @Description Needs recordings:read.
// @ID          get_recording
// @Tags        recordings
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       id path string true "Recording ID"
// @Success     200 {object} operations.RecordingView
// @Failure     403 {object} deniedJSON "missing recordings:read"
// @Failure     404 {object} errorJSON "no such project or recording"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/recordings/{id} [get]
func (h *RecordingsHandler) Get(c *gin.Context) {
	req := recordingReq(c)
	res, err := h.ops.GetRecording.Do(c.Request.Context(), restCaller(c), &req)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

// Download handles GET /projects/:pid/recordings/:id/cast. Streams the
// raw asciinema v2 cast file with text/plain content-type — players
// like asciinema-player consume it as a UTF-8 stream of newline-
// delimited JSON. Browser-side <a download> works.
//
// @Summary     Download a recording
// @Description An asciinema v2 file. Takes a Range header. Needs recordings:read.
// @ID          open_recording_cast
// @Tags        recordings
// @Produce     application/x-asciicast,json
// @Param       pid path string true "Project ID"
// @Param       id path string true "Recording ID"
// @Success     200 {file} file
// @Success     206 {file} file "the range"
// @Failure     403 {object} deniedJSON "missing recordings:read"
// @Failure     404 {object} errorJSON "no such project or recording"
// @Failure     409 {object} errorJSON "still being recorded"
// @Failure     410 {object} errorJSON "the file is gone"
// @Failure     416 {object} errorJSON "the range is not in the file"
// @Failure     503 {object} errorJSON "the server does not record"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/recordings/{id}/cast [get]
func (h *RecordingsHandler) Download(c *gin.Context) {
	req := recordingReq(c)
	ctx := c.Request.Context()
	cast, err := h.ops.OpenRecordingCast.Do(ctx, restCaller(c), &req)
	if err != nil {
		writeError(c, err)
		return
	}
	filename := cast.Filename()
	// Always an attachment: the player fetches the cast, which the
	// header does not affect, and a browser opening the URL saves the
	// file instead of rendering it. download=1 is still accepted.
	c.Header("Content-Disposition", fileAttachment(filename))
	// asciinema v2 is JSON Lines; advertise it as text. Players that
	// fetch via Range still work because http.ServeContent honours it,
	// and a range is one ranged read of the store.
	c.Header("Content-Type", "application/x-asciicast; charset=utf-8")
	c.Header("Cache-Control", "private, max-age=86400")
	rs := cast.Reader(ctx)
	defer func() { _ = rs.Close() }()
	http.ServeContent(c.Writer, c.Request, filename, cast.Info.ModTime, rs)
}

// downloadURLResponse is the body of DownloadURL.
type downloadURLResponse = operations.RecordingURL

// DownloadURL handles GET /projects/:pid/recordings/:id/download_url.
// With --objects-presign-ttl set and an S3 store it returns a
// presigned URL the browser can navigate to (an attachment download
// straight from the bucket, no CORS needed); otherwise 404, and the
// client falls back to /cast?download=1.
//
// @Summary     Get a link to a recording in the object store
// @Description The link needs no token and expires. It exists only on servers that are
// @Description set up for it (option objects-presign-ttl). Needs recordings:read.
// @ID          recording_download_url
// @Tags        recordings
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       id path string true "Recording ID"
// @Success     200 {object} operations.RecordingURL
// @Failure     403 {object} deniedJSON "missing recordings:read"
// @Failure     404 {object} errorJSON "no such project or recording, or the server does not make such links"
// @Failure     409 {object} errorJSON "still being recorded"
// @Failure     410 {object} errorJSON "the file is gone"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/recordings/{id}/download_url [get]
func (h *RecordingsHandler) DownloadURL(c *gin.Context) {
	req := recordingReq(c)
	res, err := h.ops.RecordingDownloadURL.Do(c.Request.Context(), restCaller(c), &req)
	if err != nil {
		writeError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, res)
}

// updateRecordingRequest is the body for PATCH
// /projects/:pid/recordings/:id. Only Title is editable today.
type updateRecordingRequest struct {
	Title *string `json:"title"`
}

// Update handles PATCH /projects/:pid/recordings/:id. Currently only
// the operator-editable title is mutable. A body that does not decode
// is answered 400, unless the caller would be refused.
//
// @Summary     Change the title of a recording
// @Description Needs recordings:manage.
// @ID          update_recording
// @Tags        recordings
// @Accept      json
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       id path string true "Recording ID"
// @Param       body body updateRecordingRequest true "The title"
// @Success     200 {object} operations.RecordingView
// @Failure     400 {object} errorJSON "invalid body"
// @Failure     403 {object} deniedJSON "missing recordings:manage"
// @Failure     404 {object} errorJSON "no such project or recording"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/recordings/{id} [patch]
func (h *RecordingsHandler) Update(c *gin.Context) {
	req := operations.UpdateRecordingRequest{RecordingRequest: recordingReq(c)}
	var body updateRecordingRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		writeUnparsed(c, h.ops.UpdateRecording.Check(c.Request.Context(), restCaller(c), &req), "invalid body")
		return
	}
	req.Title = body.Title
	res, err := h.ops.UpdateRecording.Do(c.Request.Context(), restCaller(c), &req)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

// Delete handles DELETE /projects/:pid/recordings/:id. Removes the DB
// row and the stored cast. Best-effort on the file: a missing or
// unreadable file is ignored so a botched recording can still be
// cleaned out of the list.
//
// @Summary     Delete a recording
// @Description Needs recordings:manage.
// @ID          delete_recording
// @Tags        recordings
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       id path string true "Recording ID"
// @Success     204
// @Failure     403 {object} deniedJSON "missing recordings:manage"
// @Failure     404 {object} errorJSON "no such project or recording"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/recordings/{id} [delete]
func (h *RecordingsHandler) Delete(c *gin.Context) {
	req := recordingReq(c)
	if _, err := h.ops.DeleteRecording.Do(c.Request.Context(), restCaller(c), &req); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// RegisterV1RecordingRoutes mounts the per-project recording routes.
// They carry authentication only: reads need recordings:read in :pid,
// renaming and deleting recordings:manage, and the recording must
// belong to :pid, which the operations check (#441).
func RegisterV1RecordingRoutes(engine *gin.Engine, h *RecordingsHandler, rbac *RBAC) {
	h.ops = operations.New(operations.Deps{
		DB: rbac.storage, Limiter: rbac.RPCThrottle(), Recordings: h.recMgr, PresignTTL: h.presignTTL,
	})
	g := engine.Group("/api/v1/projects/:pid/recordings")
	g.Use(rbac.RequireAuth())
	{
		g.GET("", h.List)
		g.GET("/:id", h.Get)
		g.GET("/:id/cast", h.Download)
		g.GET("/:id/download_url", h.DownloadURL)
		g.PATCH("/:id", h.Update)
		g.DELETE("/:id", h.Delete)
	}
}

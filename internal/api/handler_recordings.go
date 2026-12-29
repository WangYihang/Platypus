package api

import (
	"io"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/httpgzip"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/recording"
)

// RecordingsHandler serves the recordings of terminals and desktops of a project. Each route
// calls an operation, which checks the caller and that the recording is in the
// project. The cast is in the object store, its metadata in the database.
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
// @Summary     List the recordings of terminals and desktops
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
// @Param       kind query string false "Only of terminals or of desktops" Enums(terminal, desktop)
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
		Status: c.Query("status"), Kind: c.Query("kind"), Q: c.Query("q"),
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

// Download handles GET /projects/:pid/recordings/:id/cast.
//
// @Summary     Download a recording
// @Description An asciinema v2 file with what the terminal showed. What was typed is not in it:
// @Description see cast_with_input. Always the whole file, a Range header changes nothing.
// @Description Needs recordings:read.
// @ID          open_recording_cast
// @Tags        recordings
// @Produce     application/x-asciicast,json
// @Param       pid path string true "Project ID"
// @Param       id path string true "Recording ID"
// @Success     200 {file} file
// @Failure     403 {object} deniedJSON "missing recordings:read"
// @Failure     404 {object} errorJSON "no such project or recording"
// @Failure     409 {object} errorJSON "still being recorded"
// @Failure     410 {object} errorJSON "the file is gone"
// @Failure     503 {object} errorJSON "the server does not record"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/recordings/{id}/cast [get]
func (h *RecordingsHandler) Download(c *gin.Context) {
	req := recordingReq(c)
	cast, err := h.ops.OpenRecordingCast.Do(c.Request.Context(), restCaller(c), &req)
	if err != nil {
		writeError(c, err)
		return
	}
	defer func() { _ = cast.Body.Close() }()
	castHeaders(c, cast.Filename)
	c.Header("Cache-Control", "private, max-age=86400")
	// The size without the input is not known before the end, so no ranges.
	c.Header("Accept-Ranges", "none")
	c.Status(http.StatusOK)
	if _, err := io.Copy(c.Writer, cast.Body); err != nil {
		breakResponse(c)
	}
}

// DownloadWithInput handles GET /projects/:pid/recordings/:id/cast_with_input.
//
// @Summary     Download a recording with what was typed
// @Description The complete asciinema v2 file, with input events ("i"). They can hold passwords
// @Description that the terminal did not show. Takes a Range header. Each call is in the activity
// @Description log. Needs recordings:read and recordings:read-input.
// @ID          open_recording_cast_with_input
// @Tags        recordings
// @Produce     application/x-asciicast,json
// @Param       pid path string true "Project ID"
// @Param       id path string true "Recording ID"
// @Success     200 {file} file
// @Success     206 {file} file "the range"
// @Failure     403 {object} deniedJSON "missing recordings:read or recordings:read-input"
// @Failure     404 {object} errorJSON "no such project or recording"
// @Failure     409 {object} errorJSON "still being recorded"
// @Failure     410 {object} errorJSON "the file is gone"
// @Failure     416 {object} errorJSON "the range is not in the file"
// @Failure     503 {object} errorJSON "the server does not record"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/recordings/{id}/cast_with_input [get]
func (h *RecordingsHandler) DownloadWithInput(c *gin.Context) {
	req := recordingReq(c)
	cast, err := h.ops.OpenRecordingCastWithInput.Do(c.Request.Context(), restCaller(c), &req)
	if err != nil {
		writeError(c, err)
		return
	}
	defer func() { _ = cast.Body.Close() }()
	castHeaders(c, cast.Filename)
	c.Header("Cache-Control", "no-store")
	http.ServeContent(c.Writer, c.Request, cast.Filename, cast.ModTime, cast.Body)
}

// castHeaders makes a browser that opens the address save the file. The
// player fetches it, which the header does not affect.
func castHeaders(c *gin.Context, filename string) {
	c.Header("Content-Disposition", fileAttachment(filename))
	c.Header("Content-Type", "application/x-asciicast; charset=utf-8")
}

// Desktop handles GET /projects/:pid/recordings/:id/desktop.
//
// @Summary     Download the recording of a desktop
// @Description What the desktop showed, as messages of VNC in packed blocks with an index at the end.
// @Description Takes a Range header. What was typed is not in it, beyond what the screen shows: see
// @Description desktop_input. Needs recordings:read.
// @ID          open_desktop_recording
// @Tags        recordings
// @Produce     application/octet-stream,json
// @Param       pid path string true "Project ID"
// @Param       id path string true "Recording ID"
// @Success     200 {file} file
// @Success     206 {file} file "the range"
// @Failure     403 {object} deniedJSON "missing recordings:read"
// @Failure     404 {object} errorJSON "no such project or recording, or it is not of a desktop"
// @Failure     409 {object} errorJSON "still being recorded"
// @Failure     410 {object} errorJSON "the file is gone"
// @Failure     416 {object} errorJSON "the range is not in the file"
// @Failure     503 {object} errorJSON "the server does not record"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/recordings/{id}/desktop [get]
func (h *RecordingsHandler) Desktop(c *gin.Context) {
	req := recordingReq(c)
	file, err := h.ops.OpenDesktopRecording.Do(c.Request.Context(), restCaller(c), &req)
	if err != nil {
		writeError(c, err)
		return
	}
	defer func() { _ = file.Body.Close() }()
	c.Header("Content-Disposition", fileAttachment(file.Filename))
	c.Header("Content-Type", "application/octet-stream")
	c.Header("Cache-Control", "private, max-age=86400")
	http.ServeContent(c.Writer, c.Request, file.Filename, file.ModTime, file.Body)
}

// DesktopPointer handles GET /projects/:pid/recordings/:id/desktop_pointer.
//
// @Summary     Get the pointer in the recording of a desktop
// @Description A line of JSON for each event: [ms, who, "move", x, y] or [ms, who, "buttons", x, y,
// @Description bits of the buttons that are down]. Needs recordings:read.
// @ID          open_desktop_recording_pointer
// @Tags        recordings
// @Produce     application/x-ndjson,json
// @Param       pid path string true "Project ID"
// @Param       id path string true "Recording ID"
// @Success     200 {file} file
// @Failure     403 {object} deniedJSON "missing recordings:read"
// @Failure     404 {object} errorJSON "no such project or recording, or it is not of a desktop"
// @Failure     409 {object} errorJSON "still being recorded"
// @Failure     410 {object} errorJSON "the file is gone"
// @Failure     503 {object} errorJSON "the server does not record"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/recordings/{id}/desktop_pointer [get]
func (h *RecordingsHandler) DesktopPointer(c *gin.Context) {
	req := recordingReq(c)
	input, err := h.ops.OpenDesktopRecordingPointer.Do(c.Request.Context(), restCaller(c), &req)
	writeDesktopInput(c, input, err)
}

// DesktopInput handles GET /projects/:pid/recordings/:id/desktop_input.
//
// @Summary     Get what was typed in the recording of a desktop
// @Description As desktop_pointer, and also: [ms, who, "down", key, text], where key is the number of an
// @Description X11 keysym and the text is left out if the key writes none; [ms, who, "up", key]; and
// @Description [ms, who, "paste", text]. They can hold passwords. A text over 64 kB is {bytes, sha256}.
// @Description Each call is in the activity log. Needs recordings:read and recordings:read-input.
// @ID          open_desktop_recording_input
// @Tags        recordings
// @Produce     application/x-ndjson,json
// @Param       pid path string true "Project ID"
// @Param       id path string true "Recording ID"
// @Success     200 {file} file
// @Failure     403 {object} deniedJSON "missing recordings:read or recordings:read-input"
// @Failure     404 {object} errorJSON "no such project or recording, or it is not of a desktop"
// @Failure     409 {object} errorJSON "still being recorded"
// @Failure     410 {object} errorJSON "the file is gone"
// @Failure     503 {object} errorJSON "the server does not record"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/recordings/{id}/desktop_input [get]
func (h *RecordingsHandler) DesktopInput(c *gin.Context) {
	req := recordingReq(c)
	input, err := h.ops.OpenDesktopRecordingInput.Do(c.Request.Context(), restCaller(c), &req)
	writeDesktopInput(c, input, err)
}

func writeDesktopInput(c *gin.Context, input *operations.DesktopRecordingInput, err error) {
	if err != nil {
		writeError(c, err)
		return
	}
	defer func() { _ = input.Body.Close() }()
	c.Header("Content-Type", "application/x-ndjson")
	c.Header("Cache-Control", "no-store")
	c.Status(http.StatusOK)
	if _, err := io.Copy(c.Writer, input.Body); err != nil {
		breakResponse(c)
	}
}

// downloadURLResponse is the body of DownloadURL.
type downloadURLResponse = operations.RecordingURL

// DownloadURL handles GET /projects/:pid/recordings/:id/download_url. Without
// --objects-presign-ttl and an S3 store, or for a client that does not unpack zstd, it is a 404, and the client uses
// cast_with_input.
//
// @Summary     Get a link to a recording in the object store
// @Description The link is to the complete file, with what was typed. It needs no token and
// @Description expires. It exists only on servers that are set up for it (option
// @Description objects-presign-ttl), and only for a client whose Accept-Encoding has zstd, as browsers
// @Description send it: the file is packed in the store. Each link is in the activity log. Needs recordings:read and
// @Description recordings:read-input.
// @ID          recording_download_url
// @x-web-ui    true
// @Tags        recordings
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       id path string true "Recording ID"
// @Success     200 {object} operations.RecordingURL
// @Failure     403 {object} deniedJSON "missing recordings:read or recordings:read-input"
// @Failure     404 {object} errorJSON "no such project or recording, or the server does not make such links"
// @Failure     409 {object} errorJSON "still being recorded"
// @Failure     410 {object} errorJSON "the file is gone"
// @Failure     503 {object} errorJSON "the server does not record"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/recordings/{id}/download_url [get]
func (h *RecordingsHandler) DownloadURL(c *gin.Context) {
	req := operations.RecordingURLRequest{
		RecordingRequest: recordingReq(c), Unpacks: httpgzip.Accepts(c.GetHeader("Accept-Encoding"), "zstd"),
	}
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
	Title *string `json:"title" example:"Repair of the web server"`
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
// what was typed also recordings:read-input,
// renaming and deleting recordings:manage, and the recording must
// belong to :pid, which the operations check.
func RegisterV1RecordingRoutes(engine *gin.Engine, h *RecordingsHandler, rbac *RBAC) {
	deps := rbac.deps(nil)
	deps.Recordings, deps.PresignTTL = h.recMgr, h.presignTTL
	h.ops = operations.New(deps)
	g := engine.Group("/api/v1/projects/:pid/recordings")
	g.Use(rbac.RequireAuth())
	{
		g.GET("", h.List)
		g.GET("/:id", h.Get)
		g.GET("/:id/cast", h.Download)
		g.GET("/:id/cast_with_input", h.DownloadWithInput)
		g.GET("/:id/desktop", h.Desktop)
		g.GET("/:id/desktop_pointer", h.DesktopPointer)
		g.GET("/:id/desktop_input", h.DesktopInput)
		g.GET("/:id/download_url", h.DownloadURL)
		g.PATCH("/:id", h.Update)
		g.DELETE("/:id", h.Delete)
	}
}

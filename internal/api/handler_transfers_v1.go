package api

import (
	"encoding/json"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
)

// TransferRoutesDeps bundles the collaborators the transfers REST
// API needs: DB backs the transfer operations (the archive handler
// writes the rows through its recorder); Cancels lets us tear down
// in-flight transfers.
type TransferRoutesDeps struct {
	DB      *storage.DB
	RBAC    *RBAC
	Cancels *TransferCancelRegistry
	// Uploads is what runs the uploads in parts, to cancel them.
	Uploads *operations.FileUploads
}

// RegisterV1TransferRoutes mounts:
//
//	GET  /api/v1/projects/:pid/transfers
//	GET  /api/v1/projects/:pid/hosts/:hid/transfers
//	POST /api/v1/projects/:pid/transfers/:id/cancel
//	GET  /api/v1/transfers              (admin only — global)
//
// The lists page like every other list (#518): ?limit= (default 50,
// at most 200) and ?cursor= the next_cursor of the previous page,
// newest first; filters are ?status= and, on the global list, ?host_id=.
//
// All read endpoints are viewer-tier; cancel is operator-tier
// (mutating effect on an in-flight resource). The routes carry
// authentication only: the transfer operations decide (#441).
func RegisterV1TransferRoutes(engine *gin.Engine, deps TransferRoutesDeps) {
	if deps.Cancels == nil {
		deps.Cancels = NewTransferCancelRegistry()
	}
	db := deps.DB
	if db == nil {
		db = deps.RBAC.storage
	}
	ops := operations.New(operations.Deps{DB: db, Cancels: deps.Cancels, Uploads: deps.Uploads})
	auth := engine.Group("")
	auth.Use(deps.RBAC.RequireAuth())

	auth.GET("/api/v1/projects/:pid/transfers", listTransfers(ops))
	auth.GET("/api/v1/projects/:pid/hosts/:hid/transfers", listHostTransfers(ops))
	auth.POST("/api/v1/projects/:pid/transfers/:id/cancel", cancelTransfer(ops))
	auth.GET("/api/v1/transfers", listAllTransfers(ops))
}

// transferItem is the JSON shape surfaced via the REST API. The
// stored PathsJSON is parsed back into a string slice so frontends
// don't double-decode.
type transferItem struct {
	ID               string   `json:"id"`
	ProjectID        string   `json:"project_id"`
	HostID           string   `json:"host_id"`
	HostName         string   `json:"host_name,omitempty"`
	UserID           string   `json:"user_id"`
	Direction        string   `json:"direction"`
	Kind             string   `json:"kind"`
	Format           string   `json:"format"`
	Paths            []string `json:"paths"`
	Status           string   `json:"status"`
	BytesTransferred int64    `json:"bytes_transferred"`
	WireBytes        int64    `json:"wire_bytes"`
	TotalBytes       int64    `json:"total_bytes"`
	ErrorMessage     string   `json:"error_message,omitempty"`
	StartedAt        string   `json:"started_at"`
	FinishedAt       string   `json:"finished_at,omitempty"`
	// Upload is set for an upload in parts that has not ended.
	Upload *transferUpload `json:"upload,omitempty"`
}

func toTransferItem(ft *storage.FileTransfer) transferItem {
	out := transferItem{
		ID:               ft.ID,
		ProjectID:        ft.ProjectID,
		HostID:           ft.HostID,
		UserID:           ft.UserID,
		Direction:        ft.Direction,
		Kind:             ft.Kind,
		Format:           ft.Format,
		Status:           ft.Status,
		BytesTransferred: ft.BytesTransferred,
		WireBytes:        ft.WireBytes,
		TotalBytes:       ft.TotalBytes,
		ErrorMessage:     ft.ErrorMessage,
		StartedAt:        ft.StartedAt.UTC().Format("2006-01-02T15:04:05.000000000Z"),
	}
	if ft.FinishedAt != nil {
		out.FinishedAt = ft.FinishedAt.UTC().Format("2006-01-02T15:04:05.000000000Z")
	}
	out.Paths = parsePathsJSON(ft.PathsJSON)
	return out
}

// transferFilter parses the list query: ?host_id= (or the :hid of a
// per-host route), ?status=, ?direction=upload|download, ?q= (a
// substring of the paths), and the page: ?limit= (default 50, at
// most 200) and ?cursor= (next_cursor of the previous page).
func transferFilter(c *gin.Context, perHost bool) operations.TransferFilter {
	f := operations.TransferFilter{
		HostID: c.Query("host_id"), Status: c.Query("status"),
		Direction: c.Query("direction"), Query: c.Query("q"), ListPage: listPage(c),
	}
	if perHost {
		f.HostID = c.Param("hid")
	}
	return f
}

// listTransfers handles GET /projects/{pid}/transfers.
//
// @Summary     List the file transfers of a project
// @Description Newest first. Needs files:read.
// @ID          list_transfers
// @Tags        transfers
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       host_id query string false "Only this host"
// @Param       status query string false "Only with this status"
// @Param       direction query string false "Only this direction" Enums(upload, download)
// @Param       q query string false "Text in the paths"
// @Param       limit query int false "Page size (default 50, max 200)"
// @Param       cursor query string false "next_cursor of the previous page"
// @Success     200 {object} transferListResponse
// @Failure     400 {object} errorJSON "invalid limit or cursor"
// @Failure     403 {object} deniedJSON "missing files:read"
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/transfers [get]
func listTransfers(ops *operations.Service) gin.HandlerFunc { return transferList(ops, false) }

// listHostTransfers handles GET /projects/{pid}/hosts/{hid}/transfers.
//
// @Summary     List the file transfers of a host
// @Description Newest first. Needs files:read.
// @ID          list_host_transfers
// @Tags        transfers
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Param       status query string false "Only with this status"
// @Param       direction query string false "Only this direction" Enums(upload, download)
// @Param       q query string false "Text in the paths"
// @Param       limit query int false "Page size (default 50, max 200)"
// @Param       cursor query string false "next_cursor of the previous page"
// @Success     200 {object} transferListResponse
// @Failure     400 {object} errorJSON "invalid limit or cursor"
// @Failure     403 {object} deniedJSON "missing files:read"
// @Failure     404 {object} errorJSON "no such project or host"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/transfers [get]
func listHostTransfers(ops *operations.Service) gin.HandlerFunc { return transferList(ops, true) }

func transferList(ops *operations.Service, perHost bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		res, err := ops.ListTransfers.Do(c.Request.Context(), restCaller(c), &operations.ListTransfersRequest{
			Project:        c.Param("pid"),
			TransferFilter: transferFilter(c, perHost),
		})
		writeTransfers(c, res, err)
	}
}

// listAllTransfers handles GET /transfers.
//
// @Summary     List the file transfers of all projects
// @Description Newest first. Needs files:read on the server.
// @ID          list_all_transfers
// @Tags        transfers
// @Produce     json
// @Param       host_id query string false "Only this host"
// @Param       status query string false "Only with this status"
// @Param       direction query string false "Only this direction" Enums(upload, download)
// @Param       q query string false "Text in the paths"
// @Param       limit query int false "Page size (default 50, max 200)"
// @Param       cursor query string false "next_cursor of the previous page"
// @Success     200 {object} transferListResponse
// @Failure     400 {object} errorJSON "invalid limit or cursor"
// @Failure     403 {object} deniedJSON "missing files:read"
// @Security    BearerAuth
// @Router      /api/v1/transfers [get]
func listAllTransfers(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		res, err := ops.ListAllTransfers.Do(c.Request.Context(), restCaller(c), &operations.ListAllTransfersRequest{
			TransferFilter: transferFilter(c, false),
		})
		writeTransfers(c, res, err)
	}
}

// transferListResponse is one page of a transfer list, newest first.
type transferListResponse struct {
	Items []transferItem `json:"items"`
	// NextCursor is the cursor of the next page; absent on the last.
	NextCursor string `json:"next_cursor,omitempty"`
}

func writeTransfers(c *gin.Context, res *operations.ListTransfersResult, err error) {
	if err != nil {
		writeError(c, err)
		return
	}
	out := make([]transferItem, 0, len(res.Transfers))
	for _, ft := range res.Transfers {
		it := toTransferItem(ft)
		it.HostName = res.HostNames[ft.HostID]
		it.Upload = toTransferUpload(res.Uploads[ft.ID])
		out = append(out, it)
	}
	c.JSON(http.StatusOK, transferListResponse{Items: out, NextCursor: res.NextCursor})
}

// cancelTransfer adapts POST .../transfers/:id/cancel to the
// cancel_transfer operation: 202 when the cancel was delivered, 404
// for a transfer of another project or one no longer in flight.
//
// @Summary     Cancel a transfer that runs
// @Description Needs files:write.
// @ID          cancel_transfer
// @Tags        transfers
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       id path string true "Transfer ID"
// @Success     202
// @Failure     403 {object} deniedJSON "missing files:write"
// @Failure     404 {object} errorJSON "no such transfer in the project, or it does not run"
// @Failure     503 {object} errorJSON "not configured"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/transfers/{id}/cancel [post]
func cancelTransfer(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		_, err := ops.CancelTransfer.Do(c.Request.Context(), restCaller(c), &operations.CancelTransferRequest{
			Project:  c.Param("pid"),
			Transfer: c.Param("id"),
		})
		if err != nil {
			writeError(c, err)
			return
		}
		c.Status(http.StatusAccepted)
	}
}

// parsePathsJSON unmarshals the stored JSON array, returning an
// empty slice on error so the JSON output stays well-formed.
func parsePathsJSON(s string) []string {
	if s == "" {
		return []string{}
	}
	var out []string
	if err := json.Unmarshal([]byte(s), &out); err != nil || out == nil {
		return []string{}
	}
	return out
}

package api

import (
	"errors"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/operations"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// fileUploadChunkSize is the size of the FileChunk frames an upload is
// sent in (the last one is smaller). Matches the agent-side reader
// chunk size so end-to-end paste-sized uploads aren't fragmented.
const fileUploadChunkSize = 256 * 1024

// readUploadChunk fills buf from r. The frames have to be full: every
// frame costs an older agent memory besides its data, and with small
// ones operations.MaxWriteOldAgent would not fit. Not io.ReadFull, whose
// error for a last short chunk is that of a body that broke off.
func readUploadChunk(r io.Reader, buf []byte) (n int, err error) {
	for n < len(buf) && err == nil {
		var m int
		m, err = r.Read(buf[n:])
		n += m
	}
	return n, err
}

// RegisterV2FileRoutes mounts /fs/write. The fs_upload operation decides, also
// that the agent belongs to the project, so that a member of one project
// cannot reach a host of another by its id. /fs/read is in
// RegisterV2FileArchiveRoutes, as downloads are recorded as transfers.
func RegisterV2FileRoutes(engine *gin.Engine, svc *core.AgentLinkService, rbac *RBAC, audit *operations.TransferAudit) {
	ops := newRESTOperations(rbac, svc, nil)
	base := engine.Group("/api/v1/projects/:pid/agents/:agent_id")
	base.Use(rbac.RequireAuth())
	base.PUT("/fs/write", v2FileUpload(ops, audit))
}

// v2FileUpload streams the request body to the agent as FileChunk
// frames. Request body can be any size — reads happen in
// fileUploadChunkSize-sized blocks.
//
// @Summary     Write a file
// @Description Like an upload, but it is not in the list of transfers. Needs files:write.
// @ID          fs_write
// @Tags        files
// @Accept      octet-stream
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       agent_id path string true "Agent ID"
// @Param       path query string true "Absolute path on the host" example(/srv/www/index.html)
// @Param       append query bool false "Add to the end of the file instead of replacing it"
// @Param       mkdirs query bool false "Create missing directories"
// @Param       body body string true "The bytes of the file"
// @Success     200 {object} object{bytes_written=int}
// @Failure     400 {object} errorJSON "no path"
// @Failure     403 {object} deniedJSON "missing files:write"
// @Failure     404 {object} errorJSON "no such agent in the project, or it is offline"
// @Failure     408 {object} errorJSON "the caller's access ended while it ran"
// @Failure     413 {object} errorJSON "larger than the agent on this host can take"
// @Failure     501 {object} errorJSON "append, and the agent is too old for it"
// @Failure     502 {object} errorJSON "the agent failed or did not write every byte; the file may be incomplete"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/agents/{agent_id}/fs/write [put]
func v2FileUpload(ops *operations.Service, audit *operations.TransferAudit) gin.HandlerFunc {
	return func(c *gin.Context) {
		caller := restCaller(c)
		files, done, ok := openHostFiles(c, ops.FsUpload, caller, "")
		if !ok {
			return
		}
		defer done()
		path := c.Query("path")
		if path == "" {
			badRequest(c, "path query param required")
			return
		}
		appendMode := c.Query("append") == "true"
		if err := files.CheckWrite(c.Request.ContentLength, appendMode); err != nil {
			writeError(c, err)
			return
		}

		sent, err := writeFile(c, files, path, appendMode)
		failure := ""
		if err != nil {
			failure = endReason(c.Request.Context(), err)
		}
		audit.By(caller).On(files).Access(files.Host, "upload.file", path, failure, map[string]any{"bytes_transferred": sent, "append": appendMode})
		if err != nil {
			writeCutError(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"bytes_written": sent})
	}
}

// writeFile writes the body of the request to path on the host.
func writeFile(c *gin.Context, files *operations.HostFiles, path string, appendMode bool) (sent int64, err error) {
	meta, _ := proto.Marshal(&v2pb.FileWriteRequest{
		Path:   path,
		Append: appendMode,
		Mkdirs: c.Query("mkdirs") == "true",
	})
	stream, err := files.OpenContext(c.Request.Context(), v2pb.StreamType_STREAM_TYPE_FILE_WRITE, meta,
		"fs-write-"+c.Param("agent_id"))
	if err != nil {
		return 0, upstream("open stream", err)
	}
	defer func() { _ = stream.Close() }()

	var ack v2pb.FileWriteResponse
	if err := link.ReadFrame(stream, &ack); err != nil {
		return 0, upstream("read ack", err)
	}
	if ack.Error != "" {
		return 0, operations.AgentError(ack.Error)
	}
	return sendBody(stream, c.Request.Body)
}

// sendBody sends body to the agent, which has acknowledged the stream, and
// returns its size once the agent has written all of it.
func sendBody(stream io.ReadWriteCloser, body io.Reader) (sent int64, err error) {
	result := awaitWriteResult(stream)
	buf := make([]byte, fileUploadChunkSize)
	for {
		n, rerr := readUploadChunk(body, buf)
		if n > 0 {
			if err := link.WriteFrame(stream, &v2pb.FileChunk{Data: buf[:n]}); err != nil {
				return sent, result.explain(err, sent)
			}
			sent += int64(n)
		}
		if errors.Is(rerr, io.EOF) {
			return sent, result.finish(stream, sent)
		}
		if rerr != nil {
			// The caller closes the stream without the eof chunk, which
			// tells the agent that the file is cut.
			return sent, operations.Errorf(apierror.CodeInvalidArgument, "body read: %s", rerr)
		}
	}
}

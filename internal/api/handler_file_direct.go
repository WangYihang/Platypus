package api

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/direct"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Copies that go directly between a host and the computer of a user (#646,
// docs/design/direct-connection.md). A copy begins through the server. Its
// client then asks here for a direct connection, and holds the request open for
// as long as it uses it: the end of either ends both.

const (
	// directHeader: a client that knows direct connections sends it with 1. The
	// answer has the STUN servers, or directNoSTUN, if they are allowed.
	directHeader = "X-Direct"
	directNoSTUN = "none"
	// directPartHeader is on a request without a body for a part of an upload
	// that the host got directly.
	directPartHeader = "X-Direct-Part"

	directAgentWait = 10 * time.Second // for its addresses
	// directTakeWait is for the end of the request through the server, which
	// may show later than that of the direct connection.
	directTakeWait = 5 * time.Second
	// directBeat keeps proxies from closing a silent response. The switches
	// are looked at then, too.
	directBeat = 15 * time.Second
)

// directRequestJSON is what the computer says about itself.
type directRequestJSON struct {
	// Key is its Ed25519 public key for this connection.
	Key []byte `json:"key" swaggertype:"string" format:"base64" example:"1QK3xOEb8eTGWq0FQXzL0nF2hP7hUQw3yT5m3d8sR2E="`
	// Seen are its addresses (ip:port) as STUN servers see them.
	Seen []string `json:"seen" example:"203.0.113.7:50123"`
	// Own are the addresses of the computer itself.
	Own []string `json:"own" example:"192.168.1.20:50123"`
}

// directAnswerJSON is a line of the answer. The first one has all but ended.
// Lines that say nothing keep the connection open.
type directAnswerJSON struct {
	// Key of the agent.
	Key []byte `json:"key,omitempty" swaggertype:"string" format:"base64"`
	// Secret signs the packets that look for a way.
	Secret []byte   `json:"secret,omitempty" swaggertype:"string" format:"base64"`
	Seen   []string `json:"seen,omitempty"`
	Own    []string `json:"own,omitempty"`
	// Ended is why the connection is over; the last line.
	Ended string `json:"ended,omitempty"`
}

// offerDirect tells a client that asked for it that the host can be reached
// directly.
func offerDirect(c *gin.Context, deps FileArchiveDeps, host *storage.Host) {
	if c.GetHeader(directHeader) == "" || deps.Direct.Allowed(c.Request.Context(), host) != nil {
		return
	}
	servers, err := deps.Direct.STUNServers(c.Request.Context())
	if err != nil {
		log.L.WarnContext(c.Request.Context(), "direct.settings_unread", "error", err.Error())
	}
	if len(servers) == 0 {
		servers = []string{directNoSTUN}
	}
	c.Header(directHeader, strings.Join(servers, ", "))
}

// directDownload handles POST /fs/read/direct.
//
// @Summary     Connect to the host directly for a download
// @Description For a download that runs. fs_download offers it, to a
// @Description request with the header X-Direct: 1, in the header X-Direct of its answer, which
// @Description has the STUN servers to ask; one without a host is this server. The answer here
// @Description is lines of JSON, the first with what is needed to connect. The connection lasts
// @Description as long as the request. platypus-cli does all this. Needs files:read.
// @ID          fs_direct_download
// @Tags        files
// @Accept      json
// @Produce     application/x-ndjson,json
// @Param       pid path string true "Project ID"
// @Param       agent_id path string true "Agent ID"
// @Param       path query string true "Absolute path on the host" example(/var/log/nginx/error.log)
// @Param       transfer query string true "The download, from the header X-Transfer-Id of its answer" example(0199f3a0-6f0e-7c3a-9a51-3a1d2c4b5e6f)
// @Param       body body directRequestJSON true "The key and the addresses of the computer"
// @Success     200 {object} directAnswerJSON
// @Failure     400 {object} errorJSON "invalid body"
// @Failure     403 {object} deniedJSON "missing files:read"
// @Failure     404 {object} errorJSON "no such agent in the project, or it is offline; or the caller has no such download"
// @Failure     409 {object} errorJSON "direct connections are switched off, or the file changed"
// @Failure     501 {object} errorJSON "the agent is too old, or was started with --no-direct"
// @Failure     502 {object} errorJSON "the agent failed"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/agents/{agent_id}/fs/read/direct [post]
func directDownload(deps FileArchiveDeps) gin.HandlerFunc {
	return func(c *gin.Context) {
		caller, path := restCaller(c), c.Query("path")
		files, done, ok := openHostFiles(c, deps.ops.FsDownload, caller, path)
		if !ok {
			return
		}
		defer done()
		d := &fileDownload{c: c, deps: deps.by(caller).on(files), files: files, path: path, userID: caller.UserID}
		if err := d.sameFile(c.Request.Context(), c.Query("transfer")); err != nil {
			writeCutError(c, err)
			return
		}
		run := &directRun{c: c, deps: d.deps, files: files, path: path, id: d.ft.ID, download: true, taken: make(chan struct{})}
		run.serve(&v2pb.DirectRequest{Allowed: &v2pb.DirectRequest_Read{Read: &v2pb.FileReadRequest{Path: path}}})
	}
}

// directUpload handles POST /fs/uploads/{id}/direct.
//
// @Summary     Connect to the host directly for an upload in parts
// @Description As fs_direct_download; fs_upload_start offers it. A part that the host got
// @Description directly is then reported with fs_upload_part, the header X-Direct-Part: 1, its
// @Description Content-Digest and no body. Needs files:write.
// @ID          fs_direct_upload
// @Tags        files
// @Accept      json
// @Produce     application/x-ndjson,json
// @Param       pid path string true "Project ID"
// @Param       agent_id path string true "Agent ID"
// @Param       id path string true "Transfer ID of the upload"
// @Param       body body directRequestJSON true "The key and the addresses of the computer"
// @Success     200 {object} directAnswerJSON
// @Failure     400 {object} errorJSON "invalid body"
// @Failure     403 {object} deniedJSON "missing files:write, or somebody else's upload"
// @Failure     404 {object} errorJSON "no such upload to this host, or the agent is offline"
// @Failure     409 {object} errorJSON "direct connections are switched off"
// @Failure     410 {object} errorJSON "the upload has ended"
// @Failure     501 {object} errorJSON "the agent is too old, or was started with --no-direct"
// @Failure     502 {object} errorJSON "the agent failed"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/agents/{agent_id}/fs/uploads/{id}/direct [post]
func directUpload(deps FileArchiveDeps) gin.HandlerFunc {
	return func(c *gin.Context) {
		files, userID, done, ok := uploadHost(c, deps)
		if !ok {
			return
		}
		defer done()
		files, path, err := deps.Uploads.ToTakeParts(c.Request.Context(), files, userID, c.Param("id"))
		if err != nil {
			writeError(c, err)
			return
		}
		run := &directRun{c: c, deps: deps.by(restCaller(c)).on(files), files: files, path: path, id: c.Param("id")}
		run.serve(&v2pb.DirectRequest{Allowed: &v2pb.DirectRequest_UploadId{UploadId: c.Param("id")}})
	}
}

// directRun is one direct connection, seen from the server.
type directRun struct {
	c     *gin.Context
	deps  FileArchiveDeps
	files *operations.HostFiles
	path  string
	id    string // of the transfer
	out   ndjson
	at    int64
	stop  context.CancelFunc

	// The request that sends a download through the server hands its row over
	// when its client leaves it for this connection: ft is set then.
	download bool
	taken    chan struct{}
	ft       *storage.FileTransfer
	from     int64
}

func (r *directRun) serve(req *v2pb.DirectRequest) {
	c := r.c
	r.out.c = c
	if err := r.deps.Direct.Allowed(c.Request.Context(), r.files.Host); err != nil {
		writeError(c, err)
		return
	}
	var body directRequestJSON
	if err := c.ShouldBindJSON(&body); err != nil {
		badRequest(c, "invalid body: %s", err)
		return
	}
	mine, err := direct.ParseAddresses(body.Seen, body.Own)
	if err != nil {
		badRequest(c, "%s", err)
		return
	}
	ctx, cancel := context.WithCancel(c.Request.Context())
	defer cancel()
	r.stop = cancel
	req.Secret, req.PeerKey = make([]byte, direct.SecretSize), body.Key
	_, _ = rand.Read(req.Secret) // it never fails
	if req.StunServers, err = r.deps.Direct.STUNServers(ctx); err != nil {
		writeError(c, err)
		return
	}
	// The agent is asked as long as the request lasts, and a little longer: its
	// last word may come when the client is gone.
	streamCtx, end := context.WithCancel(context.WithoutCancel(ctx))
	defer end()
	stream, err := r.files.OpenDirect(streamCtx, req, "fs-direct-"+c.Param("agent_id"))
	if err != nil {
		writeError(c, upstream("open stream", err))
		return
	}
	defer link.EndStream(stream)
	defer context.AfterFunc(ctx, func() {
		if operations.AccessEnded(ctx) || c.Request.Context().Err() == nil { // not wanted any more
			link.EndStream(stream)
			return
		}
		time.AfterFunc(directTakeWait, func() { link.EndStream(stream) })
	})()

	first, theirs, err := firstReport(stream)
	if err != nil {
		upstreamError(c, "direct connection", err)
		return
	}
	clientIP, _ := netip.ParseAddr(c.ClientIP())
	hostIP, _ := netip.ParseAddr(r.files.Host.EgressIP)
	peer := &v2pb.DirectPeer{Addresses: &v2pb.DirectAddresses{}}
	peer.Addresses.Seen, peer.Addresses.Own = mine.For(theirs, clientIP).Strings()
	if err := link.WriteFrame(stream, peer); err != nil {
		upstreamError(c, "direct connection", err)
		return
	}
	answer := directAnswerJSON{Key: first.GetKey(), Secret: req.Secret}
	answer.Seen, answer.Own = theirs.For(mine, hostIP).Strings()
	// Before the answer: a client may leave the server's way as soon as it has it.
	r.deps.directs.add(r)
	defer r.deps.directs.remove(r)
	r.out.send(answer)
	r.out.send(directAnswerJSON{Ended: r.follow(ctx, laterReports(streamCtx, stream))})
}

// firstReport is what the agent says first: its key and its addresses.
func firstReport(stream io.ReadWriteCloser) (*v2pb.DirectReport, direct.Addresses, error) {
	late := time.AfterFunc(directAgentWait, func() { link.EndStream(stream) })
	defer late.Stop()
	first := &v2pb.DirectReport{}
	if err := link.ReadFrame(stream, first); err != nil {
		return nil, direct.Addresses{}, err
	}
	if first.GetCode() != "" {
		return nil, direct.Addresses{}, operations.AgentError(first.GetMessage())
	}
	theirs, err := direct.ParseAddresses(first.GetAddresses().GetSeen(), first.GetAddresses().GetOwn())
	return first, theirs, err
}

// laterReports has the reports after the first, and is closed with the stream.
func laterReports(ctx context.Context, stream io.Reader) <-chan *v2pb.DirectReport {
	reports := make(chan *v2pb.DirectReport)
	go func() {
		defer close(reports)
		for {
			rep := &v2pb.DirectReport{}
			if link.ReadFrame(stream, rep) != nil {
				return
			}
			select {
			case reports <- rep:
			case <-ctx.Done():
				return
			}
		}
	}()
	return reports
}

var errAgentGone = errors.New("the agent is gone")

// follow hears the agent until the connection ends, and returns why it did.
func (r *directRun) follow(ctx context.Context, reports <-chan *v2pb.DirectReport) string {
	beat := time.NewTicker(directBeat)
	defer beat.Stop()
	taken := r.taken // nil for an upload
	owned := false
	why, last := "", &v2pb.DirectReport{}
	for open := true; open; {
		select {
		case rep, ok := <-reports:
			if !ok {
				open = false
				break
			}
			last = rep
			r.heard(rep, owned)
			if rep.GetCode() != "" {
				why = rep.GetMessage()
			}
		case <-taken: // from now on the row is this connection's
			taken, owned = nil, true
			r.from = r.ft.BytesTransferred
		case <-beat.C:
			if err := r.beat(ctx); err != nil {
				why = err.Error()
			}
		}
	}
	switch {
	case last.GetDone():
		why = "done"
	case why == "":
		why = r.deps.cutReason(ctx, errAgentGone)
	}
	if r.download {
		r.finish(ctx, last.GetDone(), why)
	}
	return why
}

// heard takes what a report says of the way and of the position.
func (r *directRun) heard(rep *v2pb.DirectReport, owned bool) {
	if to := rep.GetConnected(); to != "" {
		r.deps.Activity.Access(r.files.Host, "file.direct", r.path, "", map[string]any{"transfer_id": r.id, "address": to})
	}
	if rep.GetPosition() > r.at {
		r.at = rep.GetPosition()
		if owned {
			r.progress()
		}
	}
}

// beat stops a connection that is no longer allowed, and returns why. Else it
// shows the client that the server is there.
func (r *directRun) beat(ctx context.Context) error {
	err := r.deps.Direct.Allowed(ctx, r.files.Host)
	if ctx.Err() != nil {
		return nil
	}
	if err != nil {
		r.stop()
		return err
	}
	r.out.send(directAnswerJSON{})
	return nil
}

// progress records how far the download is.
func (r *directRun) progress() {
	at := min(r.at, r.ft.TotalBytes) // the frames around the bytes count too
	r.ft.BytesTransferred, r.ft.WireBytes = at, at
	_ = r.deps.Recorder.UpdateProgress(context.WithoutCancel(r.c.Request.Context()), r.ft.ID, at, at, r.ft.TotalBytes)
	broadcastTransfer(r.deps, r.ft, []string{r.path})
}

// finish records the outcome of a download that ended on this connection.
func (r *directRun) finish(ctx context.Context, done bool, why string) {
	if done {
		select { // the client has left the server's way, or is about to
		case <-r.taken:
		case <-time.After(directTakeWait):
		}
	}
	switch {
	case r.deps.directs.remove(r):
		defer r.deps.Cancels.Unregister(r.id)
	case done && r.gotElsewhere():
	default:
		return // it goes on, or ended, through the server
	}
	at, status, reason := min(r.at, r.ft.TotalBytes), storage.TransferStatusFailed, why
	switch {
	case done:
		at, status, reason = r.ft.TotalBytes, storage.TransferStatusDone, ""
	case ctx.Err() != nil:
		status, reason = storage.TransferStatusCanceled, r.deps.cutReason(ctx, context.Cause(ctx))
	}
	finalizeFile(r.deps, r.ft, "download.file", status, at, reason, r.path, map[string]any{"direct_from_byte": r.from})
}

// gotElsewhere takes the row of a download whose request through the server ran
// on another replica, and ended there as canceled.
func (r *directRun) gotElsewhere() bool {
	ctx := context.WithoutCancel(r.c.Request.Context())
	ft, err := r.deps.Recorder.Get(ctx, r.id)
	if err != nil || ft.Status == storage.TransferStatusRunning || ft.Status == storage.TransferStatusDone ||
		r.deps.Recorder.Resume(ctx, r.id, ft.TotalBytes) != nil {
		return false
	}
	r.ft = ft
	return true
}

// directRuns are the direct connections that run here, one for each transfer.
type directRuns struct {
	mu sync.Mutex
	of map[string]*directRun
}

func (d *directRuns) add(r *directRun) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.of == nil {
		d.of = map[string]*directRun{}
	}
	if old := d.of[r.id]; old != nil {
		old.stop() // it was lost, and the client noticed first
	}
	d.of[r.id] = r
}

// remove reports whether r owned the row of its download.
func (d *directRuns) remove(r *directRun) (owned bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.of[r.id] != r {
		return false
	}
	delete(d.of, r.id)
	return r.ft != nil
}

// take hands the row of ft over to its direct connection, if there is one.
// Whoever cancels the download stops that from now on.
func (d *directRuns) take(ft *storage.FileTransfer, cancels *TransferCancelRegistry) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	r := d.of[ft.ID]
	if r == nil || r.ft != nil {
		return false
	}
	r.ft = ft
	cancels.Register(ft.ID, r.stop)
	close(r.taken)
	return true
}

// end stops the direct connection of a download that did not end well.
func (d *directRuns) end(id string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if r := d.of[id]; r != nil {
		r.stop()
	}
}

// sameFile finds the caller's download id, whose file must not have changed.
func (d *fileDownload) sameFile(ctx context.Context, id string) error {
	if err := d.find(ctx, id); err != nil {
		return err
	}
	if d.ft.Status != storage.TransferStatusRunning {
		return operations.Errorf(apierror.CodeConflict, "the download does not run")
	}
	mtime, err := d.files.ModTime(ctx, d.path)
	if err == nil && mtime != d.ft.SourceMtimeNS {
		err = errFileChanged()
	}
	return err
}

func registerDirect(routes *gin.RouterGroup, deps FileArchiveDeps) {
	routes.POST("/fs/read/direct", directDownload(deps))
	routes.POST("/fs/uploads/:id/direct", directUpload(deps))
}

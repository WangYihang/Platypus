package operations

import (
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/logfwd"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// The agent's side of an upload in parts: one stream per step,
// see proto/v2/file_upload.proto.

// UploadPartSize is how many bytes a part has, but for the last one.
const UploadPartSize = 8 << 20

const (
	uploadChunkSize = 256 << 10
	// maxUploadReason cuts what an agent says about a failure.
	maxUploadReason = 1 << 10
	// uploadAbortWait is how long a cancel waits for the agent.
	uploadAbortWait = 10 * time.Second
)

// UploadBody is where the bytes of an upload come from. Stop ends a Read
// that waits, from another goroutine.
type UploadBody interface {
	io.Reader
	Stop()
}

// uploadReplyError is an agent's refusal of a step.
type uploadReplyError struct{ reply *v2pb.FileUploadReply }

func (e *uploadReplyError) Error() string { return e.reply.GetError() + ": " + e.reply.GetMessage() }

// replyCode is the agent's error code in err, or "".
func replyCode(err error) string {
	if re, ok := errors.AsType[*uploadReplyError](err); ok {
		return re.reply.GetError()
	}
	return ""
}

// uploadStepError is the caller's error for a step that failed.
func uploadStepError(err error) error {
	var re *uploadReplyError
	if !errors.As(err, &re) {
		if _, ok := errors.AsType[*Error](err); ok {
			return err
		}
		return Upstream("upload", err)
	}
	msg := re.reply.GetMessage()
	switch re.reply.GetError() {
	case "no_space":
		return Errorf(apierror.CodeNoSpace, "no room on the host: %s", msg)
	case "target_exists":
		return Errorf(apierror.CodeAlreadyExists, "%s", msg)
	case "target_unsupported", "broken_link":
		return Errorf(apierror.CodeConflict, "%s", msg)
	case "unsupported_type":
		return uploadNeedsUpgrade()
	case "target_changed": // of a start with exact
		return Errorf(apierror.CodeConflict, "the folder was replaced, or a link is in the way: %s", msg)
	case "unknown_upload", "parts_lost", "checksum":
		return Errorf(apierror.CodeGone, "%s", msg)
	}
	return AgentError(msg)
}

func uploadNeedsUpgrade() *Error {
	return Errorf(apierror.CodeNeedsAgentUpgrade, "%smissing feature %s",
		plugincompat.NeedsUpgradePrefix, plugincompat.FeatureFileUploadParts)
}

// openUploadStep opens the stream of a step. ctx ends the opening only: a
// refusal by the agent must still be read when it is over, see
// sendUploadPart, so the caller ends what it does with the stream.
func openUploadStep(ctx context.Context, files *HostFiles, req *v2pb.FileUploadRequest) (io.ReadWriteCloser, error) {
	meta, err := proto.Marshal(req)
	if err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, context.Cause(ctx)
	}
	streamCtx, end := context.WithCancel(context.WithoutCancel(ctx))
	opened := context.AfterFunc(ctx, end)
	stream, err := files.OpenContext(streamCtx, v2pb.StreamType_STREAM_TYPE_FILE_UPLOAD, meta, "fs-upload-"+req.GetUploadId())
	if err != nil {
		end()
		return nil, err
	}
	if !opened() {
		_ = stream.Close()
		return nil, context.Cause(ctx)
	}
	return &uploadStream{ReadWriteCloser: stream, end: end}, nil
}

// uploadStream releases its context when it is closed.
type uploadStream struct {
	io.ReadWriteCloser
	end func()
}

func (s *uploadStream) Close() error {
	defer s.end()
	return s.ReadWriteCloser.Close()
}

func (s *uploadStream) SetReadDeadline(t time.Time) error {
	if d, ok := s.ReadWriteCloser.(interface{ SetReadDeadline(time.Time) error }); ok {
		return d.SetReadDeadline(t)
	}
	return errors.ErrUnsupported
}

func (s *uploadStream) SetWriteDeadline(t time.Time) error {
	if d, ok := s.ReadWriteCloser.(interface{ SetWriteDeadline(time.Time) error }); ok {
		return d.SetWriteDeadline(t)
	}
	return errors.ErrUnsupported
}

// uploadStep runs a step that sends nothing and returns its last answer.
func uploadStep(ctx context.Context, files *HostFiles, req *v2pb.FileUploadRequest) (*v2pb.FileUploadReply, error) {
	stream, err := openUploadStep(ctx, files, req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = stream.Close() }()
	defer context.AfterFunc(ctx, func() { endRead(stream) })()
	finish := req.GetFinish() != nil
	for {
		r, err := readUploadReply(stream)
		if err != nil {
			return nil, errors.Join(ctx.Err(), err)
		}
		if !finish || r.GetDone() {
			return r, nil
		}
	}
}

func readUploadReply(stream io.Reader) (*v2pb.FileUploadReply, error) {
	r := &v2pb.FileUploadReply{}
	if err := link.ReadFrame(stream, r); err != nil {
		return nil, err
	}
	if r.GetError() != "" {
		CleanReported(r)
		r.Message, _ = logfwd.Truncate(r.GetMessage(), maxUploadReason)
		return nil, &uploadReplyError{r}
	}
	return r, nil
}

// endRead and endWrite end a call that waits on an agent stream.
func endRead(stream io.Closer) {
	if d, ok := stream.(interface{ SetReadDeadline(time.Time) error }); !ok || d.SetReadDeadline(time.Now()) != nil {
		_ = stream.Close()
	}
}

func endWrite(stream io.Closer) {
	if d, ok := stream.(interface{ SetWriteDeadline(time.Time) error }); !ok || d.SetWriteDeadline(time.Now()) != nil {
		_ = stream.Close()
	}
}

// uploadPart is one part on its way.
type uploadPart struct {
	id       string
	offset   int64
	size     int64
	progress func(sent int64) // of this part; may be nil
	// digest, when set, is what the part's SHA-256 must be.
	digest []byte
}

// sendUploadPart sends p from body to the agent and returns its SHA-256
// once the agent has it on disk.
func sendUploadPart(ctx context.Context, files *HostFiles, p uploadPart, body UploadBody) ([]byte, error) {
	stream, err := openUploadStep(ctx, files, &v2pb.FileUploadRequest{UploadId: p.id,
		Step: &v2pb.FileUploadRequest_Part{Part: &v2pb.FileUploadPart{Offset: p.offset}}})
	if err != nil {
		return nil, err
	}
	defer func() { _ = stream.Close() }()
	defer context.AfterFunc(ctx, func() { endRead(stream) })()

	// An answer before the end is a refusal: it stops the sending.
	sending, stopSending := context.WithCancel(ctx)
	defer stopSending()
	stopped := make(chan struct{})
	unhook := context.AfterFunc(sending, func() {
		defer close(stopped)
		endWrite(stream)
		body.Stop()
	})
	answer := make(chan error, 1)
	linkEnded := false
	go func() {
		_, err := readUploadReply(stream)
		linkEnded = err != nil && ctx.Err() == nil // and nothing here ended it
		answer <- err
		if err != nil {
			stopSending() // else it has the whole part, and the next one needs body
		}
	}()
	sum, sendErr := pumpUploadPart(stream, p, body)
	if !unhook() {
		<-stopped // body is the request's: not to be used after it
	}
	if sendErr != nil && sending.Err() == nil {
		return nil, sendErr // the client's side; the agent drops what it got
	}
	err = <-answer
	// An HTTP server cancels the context of a request whose body it
	// cannot read, so ctx alone does not tell who ended this.
	switch {
	case replyCode(err) != "":
		return nil, err
	case sendErr != nil && KindOf(sendErr) == apierror.CodeTimeout:
		return nil, sendErr
	case linkEnded: // sendErr and ctx only follow from that
		return nil, err
	case ctx.Err() != nil:
		return nil, &Error{Kind: apierror.CodeCanceled, Msg: "canceled", Err: ctx.Err()}
	}
	if err = errors.Join(sendErr, err); err != nil {
		return nil, err
	}
	return sum, nil
}

// pumpUploadPart copies the next p.size bytes of body.
func pumpUploadPart(stream io.Writer, p uploadPart, body io.Reader) ([]byte, error) {
	h := sha256.New()
	buf := make([]byte, uploadChunkSize)
	for sent := int64(0); sent < p.size; {
		n, err := io.ReadFull(body, buf[:min(int64(len(buf)), p.size-sent)])
		if err != nil {
			return nil, bodyError(err)
		}
		h.Write(buf[:n])
		if err := link.WriteFrame(stream, &v2pb.FileChunk{Data: buf[:n]}); err != nil {
			return nil, err
		}
		sent += int64(n)
		if p.progress != nil {
			p.progress(sent)
		}
	}
	sum := h.Sum(nil)
	if p.digest != nil && string(p.digest) != string(sum) {
		return nil, Errorf(apierror.CodeInvalidArgument, "the part does not match its Content-Digest")
	}
	return sum, link.WriteFrame(stream, &v2pb.FileChunk{Eof: true})
}

func bodyError(err error) error {
	if _, ok := errors.AsType[*Error](err); ok {
		return err
	}
	return &Error{Kind: apierror.CodeInvalidArgument, Msg: "read the request's body: " + err.Error(), Err: err}
}

// nextChain is the chain of FileUploadFinish after one more part.
func nextChain(chain, partSum []byte) []byte {
	sum := sha256.Sum256(append(append(make([]byte, 0, 2*sha256.Size), chain...), partSum...))
	return sum[:]
}

// ErrOldWrite: UploadWhole changed nothing on the host, and a plain
// FILE_WRITE stream may still work.
var ErrOldWrite = errors.New("upload: use a FILE_WRITE stream")

// WholeUpload is a file that arrives in one request.
type WholeUpload struct {
	ID       string
	Path     string
	Size     int64
	Mkdirs   bool
	Progress func(sent int64)
}

// UploadWhole sends a file that arrives in one request the way uploads
// in parts go, so that a failure leaves no half file: it replaces the
// target when everything is there, or not at all. It returns ErrOldWrite
// for an older agent, and for a target that can only be written in
// place: a mounted file, a folder the agent may not write in.
func UploadWhole(ctx context.Context, files *HostFiles, w WholeUpload, body UploadBody) error {
	if !plugincompat.Resolve(files.Host.AgentSupport).HasFeature(plugincompat.FeatureFileUploadParts) {
		return ErrOldWrite
	}
	_, err := uploadStep(ctx, files, &v2pb.FileUploadRequest{UploadId: w.ID, Step: &v2pb.FileUploadRequest_Open{
		Open: &v2pb.FileUploadOpen{Path: w.Path, Size: w.Size, PartSize: UploadPartSize, Mkdirs: w.Mkdirs, Replace: true, KeepSeconds: 3600},
	}})
	switch replyCode(err) {
	case "unsupported_type", "target_unsupported", "io":
		return ErrOldWrite
	}
	if err != nil {
		return uploadStepError(err)
	}
	if err := sendWhole(ctx, files, w, body); err != nil {
		if replyCode(abortUpload(context.WithoutCancel(ctx), files, w.ID)) == "finished" {
			return nil // only the answer was lost
		}
		return uploadStepError(err)
	}
	return nil
}

func sendWhole(ctx context.Context, files *HostFiles, w WholeUpload, body UploadBody) error {
	chain := make([]byte, sha256.Size)
	for off := int64(0); off < w.Size; off += UploadPartSize {
		sum, err := sendUploadPart(ctx, files, uploadPart{id: w.ID, offset: off, size: min(UploadPartSize, w.Size-off),
			progress: func(sent int64) { w.Progress(off + sent) }}, body)
		if err != nil {
			return err
		}
		chain = nextChain(chain, sum)
	}
	_, err := uploadStep(ctx, files, finishStep(w.ID, chain, true))
	return err
}

func finishStep(id string, chain []byte, replace bool) *v2pb.FileUploadRequest {
	return &v2pb.FileUploadRequest{UploadId: id, Step: &v2pb.FileUploadRequest_Finish{
		Finish: &v2pb.FileUploadFinish{Chain: chain, Replace: replace}}}
}

// abortUpload deletes what the host has of an upload. Best effort: the
// agent cleans up by itself later.
func abortUpload(ctx context.Context, files *HostFiles, id string) error {
	ctx, cancel := context.WithTimeout(ctx, uploadAbortWait)
	defer cancel()
	_, err := uploadStep(ctx, files, &v2pb.FileUploadRequest{UploadId: id,
		Step: &v2pb.FileUploadRequest_Abort{Abort: &v2pb.FileUploadAbort{}}})
	return err
}

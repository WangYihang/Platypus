package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/operations"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

const (
	// readPiece is how much of a file one agent stream sends. Agents
	// without plugincompat.FeatureStreamResultsFreed end a longer one
	// early, after 60 to 95 MiB.
	readPiece = 32 << 20
	// An unfinished stream is read to its end up to these limits.
	drainBytes = 128 << 20
	drainTime  = 30 * time.Second
)

// errCutShort is a stream that ended without its last chunk: the plugin
// ends every file and archive with one, so the agent broke off.
var errCutShort = errors.New("the agent ended the stream early; the data is incomplete")

// chunkStream is an agent stream of FileChunks. Reads fail once ctx, that
// of openChunks, ends. The stream itself lasts until close is done with it.
type chunkStream struct {
	io.ReadWriteCloser
	end     context.CancelFunc // ends the stream at once
	stopCut func() bool
	cut     chan struct{}
	ended   bool // the agent is done with the stream
	closed  bool
	// closing is enough to make the agent stop
	stopsOnClose bool
}

func openChunks(ctx context.Context, files *operations.HostFiles, typ v2pb.StreamType, req proto.Message, tag string) (*chunkStream, error) {
	meta, _ := proto.Marshal(req)
	// The stream outlives ctx, for close to read the rest; until it is
	// open, ctx ends it.
	streamCtx, end := context.WithCancel(context.WithoutCancel(ctx))
	opened := context.AfterFunc(ctx, end)
	stream, err := files.OpenContext(streamCtx, typ, meta, tag)
	if err == nil && !opened() {
		_ = stream.Close()
		err = context.Cause(ctx)
	}
	if err != nil {
		end()
		return nil, upstream("open stream", err)
	}
	s := &chunkStream{ReadWriteCloser: stream, end: end, cut: make(chan struct{}), stopsOnClose: files.StopsOnClose}
	s.stopCut = context.AfterFunc(ctx, func() {
		defer close(s.cut)
		if !s.setReadDeadline(time.Now().Add(-time.Second)) {
			end()
		}
	})
	return s, nil
}

func (s *chunkStream) setReadDeadline(t time.Time) bool {
	dl, ok := s.ReadWriteCloser.(interface{ SetReadDeadline(time.Time) error })
	return ok && dl.SetReadDeadline(t) == nil
}

// next returns the next chunk; an error the agent reports in one is
// returned as such.
func (s *chunkStream) next() (*v2pb.FileChunk, error) {
	ch := &v2pb.FileChunk{}
	if err := link.ReadFrame(s, ch); err != nil {
		if errors.Is(err, io.EOF) {
			s.ended, err = true, errCutShort
		}
		return ch, err
	}
	s.ended = ch.Eof
	if ch.Error != "" {
		return ch, operations.AgentError(ch.Error)
	}
	return ch, nil
}

// close ends the stream. Closing it is not enough for an older agent in
// the middle of a file: only this side is closed then, the agent waits
// minutes for us to read on, and holds one of the plugin's few instances
// meanwhile. So the rest is read and dropped, in the background.
func (s *chunkStream) close() {
	if s.closed {
		return
	}
	s.closed = true
	if !s.stopCut() {
		<-s.cut
	}
	if s.ended || s.stopsOnClose || !s.setReadDeadline(time.Now().Add(drainTime)) {
		_ = s.Close()
		s.end()
		return
	}
	go func() {
		defer s.end()
		_, _ = io.CopyN(io.Discard, s, drainBytes)
		_ = s.Close()
	}()
}

// fileRead reads a file of an agent in pieces of readPiece.
type fileRead struct {
	ctx      context.Context
	files    *operations.HostFiles
	path     string
	tag      string
	size     int64 // of the whole file
	pos, end int64 // what is still to read
	pieceEnd int64
	stream   *chunkStream
}

// openFileRead opens path from offset on; length 0 is up to its end. The
// caller closes the result.
func openFileRead(ctx context.Context, files *operations.HostFiles, path, tag string, offset, length int64) (*fileRead, error) {
	r := &fileRead{ctx: ctx, files: files, path: path, tag: tag, pos: offset}
	n := int64(readPiece)
	if length > 0 {
		n = min(n, length)
	}
	size, err := r.open(n)
	if err != nil {
		return nil, err
	}
	r.size, r.end = size, size
	if length > 0 && length < size-offset {
		r.end = offset + length
	}
	return r, nil
}

// open starts the next piece, of n bytes, and returns the file's size.
func (r *fileRead) open(n int64) (int64, error) {
	stream, err := openChunks(r.ctx, r.files, v2pb.StreamType_STREAM_TYPE_FILE_READ,
		&v2pb.FileReadRequest{Path: r.path, Offset: r.pos, Length: n}, r.tag)
	if err != nil {
		return 0, err
	}
	var hdr v2pb.FileReadResponse
	if err := link.ReadFrame(stream, &hdr); err != nil {
		stream.close()
		return 0, upstream("read header", err)
	}
	if hdr.Error != "" {
		stream.close()
		return 0, operations.AgentError(hdr.Error)
	}
	r.stream, r.pieceEnd = stream, r.pos+n
	return hdr.Size, nil
}

// next returns the next bytes, io.EOF after the last ones.
func (r *fileRead) next() ([]byte, error) {
	for {
		if r.stream.ended {
			if err := r.openNext(); err != nil {
				return nil, err
			}
		}
		ch, err := r.stream.next()
		if err != nil {
			return nil, err
		}
		if len(ch.Data) > 0 {
			r.pos += int64(len(ch.Data))
			if r.pos > r.pieceEnd {
				return nil, errors.New("the agent sent more than was asked for")
			}
			return ch.Data, nil
		}
	}
}

// openNext goes on after a piece; io.EOF when it was the last one.
func (r *fileRead) openNext() error {
	if r.pos >= r.end {
		return io.EOF
	}
	if r.pos < r.pieceEnd {
		return fmt.Errorf("the file ended at %d of %d bytes", r.pos, r.end)
	}
	// The next one first: a server that stops waits for a link with streams.
	last, ctx := r.stream, r.ctx
	r.ctx = link.ContinuingStream(ctx)
	_, err := r.open(min(readPiece, r.end-r.pos))
	r.ctx = ctx
	if err != nil {
		return err
	}
	last.close()
	return nil
}

func (r *fileRead) close() { r.stream.close() }

// breakResponse makes the client see a response that has begun as
// failed: returning would end it cleanly, and what is missing would go
// unnoticed. A write deadline in the past closes an HTTP/1 connection
// and resets an HTTP/2 stream. (gin's recovery swallows the panic with
// http.ErrAbortHandler that net/http has for this.)
func breakResponse(c *gin.Context) {
	_ = http.NewResponseController(c.Writer).SetWriteDeadline(time.Now().Add(-time.Second))
}

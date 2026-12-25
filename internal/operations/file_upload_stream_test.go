package operations

import (
	"bytes"
	"io"
	"net"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// lateConn has written some time before its Write returns.
type lateConn struct{ net.Conn }

func (c lateConn) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	time.Sleep(time.Millisecond)
	return n, err
}

// stoppableBody has nothing more once it is stopped, as that of a request.
type stoppableBody struct {
	io.Reader
	stopped atomic.Bool
}

func (b *stoppableBody) Stop() { b.stopped.Store(true) }

func (b *stoppableBody) Read(p []byte) (int, error) {
	if b.stopped.Load() {
		return 0, os.ErrDeadlineExceeded
	}
	return b.Reader.Read(p)
}

// The agent may have answered for a part before the server knows that it has
// sent it all. The next part still comes from the same body.
func TestSendWhole_AnswerBeforeTheWriteReturns(t *testing.T) {
	links := core.NewAgentLinkService()
	links.Register("a", fakeStreamSessionOver(t, func(c net.Conn) net.Conn { return lateConn{c} }, func(hdr *v2pb.StreamHeader, stream io.ReadWriteCloser) {
		var req v2pb.FileUploadRequest
		_ = proto.Unmarshal(hdr.GetMetadata(), &req)
		for c := (&v2pb.FileChunk{}); req.GetPart() != nil && !c.GetEof(); {
			if link.ReadFrame(stream, c) != nil {
				return
			}
		}
		_ = link.WriteFrame(stream, &v2pb.FileUploadReply{Done: true})
	}))
	files := (&FileUploads{links: links}).hostFiles(&storage.Host{AgentID: "a"})
	const size = 2*UploadPartSize + 1
	body := &stoppableBody{Reader: bytes.NewReader(make([]byte, size))}
	if err := sendWhole(t.Context(), files, WholeUpload{ID: "x", Size: size, Progress: func(int64) {}}, body); err != nil {
		t.Error(err)
	}
}

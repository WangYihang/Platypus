package api

import (
	"io"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/operations"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// fileWriteResult is the agent's answer to a FILE_WRITE. It is awaited
// from the first chunk on: an agent that gives up half way (disk full)
// answers and stops reading, and a write to it would otherwise block on
// the full window.
type fileWriteResult struct {
	done chan struct{}
	res  v2pb.FileWriteResult
	err  error
}

// awaitWriteResult reads the answer in the background and then closes
// the stream, which ends a blocked write.
func awaitWriteResult(stream io.ReadWriteCloser) *fileWriteResult {
	r := &fileWriteResult{done: make(chan struct{})}
	go func() {
		r.err = link.ReadFrame(stream, &r.res)
		close(r.done)
		_ = stream.Close()
	}()
	return r
}

// finish tells the agent that all sent bytes are there and waits until it
// wrote them.
func (r *fileWriteResult) finish(stream io.Writer, sent int64) error {
	if err := link.WriteFrame(stream, &v2pb.FileChunk{Eof: true}); err != nil {
		return r.explain(err, sent)
	}
	return r.check(sent)
}

// check waits for the answer and returns nil only when the agent wrote
// all sent bytes.
func (r *fileWriteResult) check(sent int64) error {
	<-r.done
	switch {
	case r.err != nil:
		return incompleteFile(apierror.CodeUpstream, "the agent stopped without a result: "+r.err.Error())
	case r.res.Error != "":
		e := operations.AgentError(r.res.Error)
		return incompleteFile(e.Kind, e.Msg)
	case r.res.BytesWritten != sent:
		return operations.Errorf(apierror.CodeUpstream,
			"the agent wrote %d of %d bytes; the file on the host is incomplete", r.res.BytesWritten, sent)
	}
	return nil
}

// explain is why sending to the agent failed with werr: its answer, if
// it gave one.
func (r *fileWriteResult) explain(werr error, sent int64) error {
	select {
	case <-r.done:
		if err := r.check(sent); err != nil {
			return err
		}
	default:
	}
	return incompleteFile(apierror.CodeUpstream, "write chunk: "+werr.Error())
}

func incompleteFile(code apierror.Code, msg string) error {
	return operations.Errorf(code, "%s; the file on the host is incomplete", msg)
}

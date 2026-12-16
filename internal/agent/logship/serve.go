package logship

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/logfwd"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Opener opens a stream on the link; *link.Session implements it.
type Opener interface {
	OpenContext(ctx context.Context, t v2pb.StreamType, metadata []byte, correlationID string) (io.ReadWriteCloser, error)
}

// ErrRejected means the server refused the log stream (a server
// without log forwarding): the shipper stops for this link.
var ErrRejected = errors.New("logship: server refused the log stream")

// Serve forwards the buffer over o until ctx ends or the server
// refuses the stream, reopening the stream (after RetryInterval) when
// it fails while the link is up. Run it once per link, in its own
// goroutine; it returns when ctx is cancelled.
func (s *Shipper) Serve(ctx context.Context, o Opener) error {
	for {
		err := s.run(ctx, o)
		if ctx.Err() != nil {
			return nil
		}
		if errors.Is(err, ErrRejected) {
			return err
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(s.opts.RetryInterval):
		}
	}
}

// run serves one stream until it fails or ctx ends.
func (s *Shipper) run(ctx context.Context, o Opener) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	stream, err := o.OpenContext(ctx, v2pb.StreamType_STREAM_TYPE_LOG_FORWARD, nil, "log-forward")
	if err != nil {
		return err
	}
	defer func() { _ = stream.Close() }()
	go func() {
		cancel(s.readControl(stream))
	}()
	go func() {
		<-ctx.Done()
		_ = stream.Close()
	}()
	err = s.sendLoop(ctx, stream)
	if cause := context.Cause(ctx); cause != nil && !errors.Is(cause, context.Canceled) {
		return cause
	}
	return err
}

// readControl applies the server's control frames until the stream
// ends. A refusal returns ErrRejected.
func (s *Shipper) readControl(r io.Reader) error {
	for {
		var ctl v2pb.LogForwardControl
		if err := link.ReadFrame(r, &ctl); err != nil {
			return fmt.Errorf("logship: read control: %w", err)
		}
		if ctl.GetRejectCode() != "" {
			return fmt.Errorf("%w: %s: %s", ErrRejected, ctl.GetRejectCode(), ctl.GetRejectMessage())
		}
		if ctl.GetConfig() != nil {
			s.SetLevel(logfwd.LevelFromConfig(ctl.GetConfig()))
		}
	}
}

// sendLoop flushes every FlushInterval, or as soon as a full batch is
// waiting, until a write fails or ctx ends.
func (s *Shipper) sendLoop(ctx context.Context, w io.Writer) error {
	t := time.NewTicker(s.opts.FlushInterval)
	defer t.Stop()
	var reported *v2pb.LogDropCounts
	for {
		var err error
		if reported, err = s.flush(w, reported); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		case <-s.wake:
		}
	}
}

// flush writes the buffer out in batches, removing each batch once
// written. A batch is also sent with no records when the drop counts
// changed since they were last reported.
func (s *Shipper) flush(w io.Writer, reported *v2pb.LogDropCounts) (*v2pb.LogDropCounts, error) {
	for {
		recs := s.buf.peek(s.opts.BatchRecords, s.opts.BatchBytes)
		drops := s.dropCounts()
		if len(recs) == 0 && proto.Equal(drops, reported) {
			return reported, nil
		}
		if err := link.WriteFrame(w, &v2pb.LogBatch{Records: recs, Dropped: drops}); err != nil {
			return reported, err
		}
		reported = drops
		if len(recs) == 0 {
			return reported, nil
		}
		s.buf.commit(recs[len(recs)-1].GetSeq())
		s.sent.Add(uint64(len(recs)))
	}
}

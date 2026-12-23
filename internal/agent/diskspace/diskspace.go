// Package diskspace finds what uses the space of a file system (#582,
// docs/design/ops-plugins.md). It reads names, sizes and links, opens no file
// and changes nothing. Only Linux is searched.
package diskspace

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync/atomic"
	"time"

	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

const (
	progressEvery = time.Second
	// endingWait is how long a search waits for one that was just cancelled.
	endingWait = 2 * time.Second
)

// Searcher answers STREAM_TYPE_DISK_SPACE, one search at a time.
type Searcher struct {
	running chan struct{}
	search  func(ctx context.Context, mountpoint string, p *progress) (*v2pb.DiskSpaceResult, error)
}

// New returns the Searcher of this host.
func New() *Searcher {
	return &Searcher{running: make(chan struct{}, 1), search: search}
}

// failure is an error with a code of DiskSpaceReply.error.
type failure struct{ code, message string }

func (f *failure) Error() string { return f.message }

func fail(code, format string, args ...any) error {
	return &failure{code: code, message: fmt.Sprintf(format, args...)}
}

// progress is what a running search has seen.
type progress struct{ files, directories, bytes atomic.Uint64 }

// Handle answers req and closes stream. The search ends when the server closes
// its side.
func (s *Searcher) Handle(ctx context.Context, stream io.ReadWriteCloser, req *v2pb.DiskSpaceRequest) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer func() { _ = stream.Close() }()
	go func() {
		_, _ = io.Copy(io.Discard, stream)
		cancel()
		// A write that waits for the server to read on ends too.
		_ = stream.Close()
	}()
	start, p := time.Now(), &progress{}
	// A disk that does not answer blocks the reader, so nobody waits for it.
	done := make(chan *v2pb.DiskSpaceReply, 1)
	if req.GetMountpoint() == "" {
		go func() {
			list, err := fileSystems(ctx)
			done <- reply(&v2pb.DiskSpaceReply{FileSystems: &v2pb.DiskSpaceFileSystems{FileSystems: list}}, err)
		}()
	} else {
		if !s.begin(ctx) {
			return link.WriteFrame(stream, reply(nil, fail("busy", "a search is running on this host")))
		}
		go func() {
			defer func() { <-s.running }()
			res, err := s.search(ctx, req.GetMountpoint(), p)
			if err == nil {
				res.DurationMs = uint32(time.Since(start).Milliseconds()) //nolint:gosec // G115: minutes
			}
			done <- reply(&v2pb.DiskSpaceReply{Result: res}, err)
		}()
	}
	tick := time.NewTicker(progressEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case r := <-done:
			return link.WriteFrame(stream, r)
		case <-tick.C:
		}
		err := link.WriteFrame(stream, &v2pb.DiskSpaceReply{Progress: &v2pb.DiskSpaceProgress{
			Files: p.files.Load(), Directories: p.directories.Load(), Bytes: p.bytes.Load(),
			ElapsedMs: uint32(time.Since(start).Milliseconds()), //nolint:gosec // G115: minutes
		}})
		if err != nil {
			return err
		}
	}
}

// begin takes the only place for a search.
func (s *Searcher) begin(ctx context.Context) bool {
	wait := time.NewTimer(endingWait)
	defer wait.Stop()
	select {
	case s.running <- struct{}{}:
		return true
	case <-wait.C:
	case <-ctx.Done():
	}
	return false
}

func reply(r *v2pb.DiskSpaceReply, err error) *v2pb.DiskSpaceReply {
	if err == nil {
		return r
	}
	var f *failure
	if !errors.As(err, &f) {
		f = &failure{code: "failed", message: err.Error()}
	}
	return &v2pb.DiskSpaceReply{Error: f.code, Message: f.message}
}

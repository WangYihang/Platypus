package recording

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/WangYihang/Platypus/internal/objstore"
)

// Joined reads several objects as one file. It opens one at a time.
type Joined struct {
	ctx   context.Context
	store objstore.Store
	parts []objstore.Info
	size  int64
	at    int64
	open  io.ReadCloser // from at to the end of its part
}

func newJoined(ctx context.Context, store objstore.Store, parts []objstore.Info) *Joined {
	j := &Joined{ctx: ctx, store: store, parts: parts}
	for _, part := range parts {
		j.size += part.Size
	}
	return j
}

// Size is that of all parts.
func (j *Joined) Size() int64 { return j.size }

// ModTime is that of the last part.
func (j *Joined) ModTime() time.Time { return j.parts[len(j.parts)-1].ModTime }

func (j *Joined) Read(p []byte) (int, error) {
	for {
		if j.open == nil {
			if err := j.openAt(); err != nil {
				return 0, err
			}
		}
		n, err := j.open.Read(p)
		j.at += int64(n)
		if !errors.Is(err, io.EOF) {
			return n, err
		}
		if err := j.Close(); err != nil || n > 0 {
			return n, err
		}
	}
}

func (j *Joined) openAt() error {
	offset := j.at
	for _, part := range j.parts {
		if offset < part.Size {
			r, _, err := j.store.Get(j.ctx, part.Key, &objstore.Range{Offset: offset, Length: -1})
			j.open = r
			return err
		}
		offset -= part.Size
	}
	return io.EOF
}

// Seek implements io.Seeker.
func (j *Joined) Seek(offset int64, whence int) (int64, error) {
	switch whence {
	case io.SeekCurrent:
		offset += j.at
	case io.SeekEnd:
		offset += j.size
	}
	if offset < 0 {
		return 0, errors.New("recording: a place before the beginning")
	}
	if offset != j.at {
		if err := j.Close(); err != nil {
			return 0, err
		}
	}
	j.at = offset
	return offset, nil
}

// Close closes the part that is open.
func (j *Joined) Close() error {
	if j.open == nil {
		return nil
	}
	err := j.open.Close()
	j.open = nil
	return err
}

package objstore

import (
	"context"
	"errors"
	"fmt"
	"io"
)

// ReadSeeker adapts an object to io.ReadSeeker for http.ServeContent:
// seeking is free, and the first Read after a seek opens one ranged
// Get from that offset to the end. A Range request is therefore served
// by a single ranged read of the store, never by reading and
// discarding a prefix.
type ReadSeeker struct {
	ctx  context.Context
	s    Store
	key  string
	size int64
	off  int64
	r    io.ReadCloser
}

// NewReadSeeker returns a ReadSeeker over key, whose size the caller
// already knows (from Stat or Get).
func NewReadSeeker(ctx context.Context, s Store, key string, size int64) *ReadSeeker {
	return &ReadSeeker{ctx: ctx, s: s, key: key, size: size}
}

// Read reads from the current offset.
func (rs *ReadSeeker) Read(p []byte) (int, error) {
	if rs.off >= rs.size {
		return 0, io.EOF
	}
	if rs.r == nil {
		r, _, err := rs.s.Get(rs.ctx, rs.key, &Range{Offset: rs.off, Length: -1})
		if err != nil {
			return 0, err
		}
		rs.r = r
	}
	n, err := rs.r.Read(p)
	rs.off += int64(n)
	return n, err
}

// Seek moves the offset; the open reader (if any) is dropped unless
// the offset is unchanged.
func (rs *ReadSeeker) Seek(offset int64, whence int) (int64, error) {
	var abs int64
	switch whence {
	case io.SeekStart:
		abs = offset
	case io.SeekCurrent:
		abs = rs.off + offset
	case io.SeekEnd:
		abs = rs.size + offset
	default:
		return 0, errors.New("objstore: invalid whence")
	}
	if abs < 0 {
		return 0, fmt.Errorf("objstore: negative seek offset %d", abs)
	}
	if abs != rs.off && rs.r != nil {
		_ = rs.r.Close()
		rs.r = nil
	}
	rs.off = abs
	return abs, nil
}

// Close releases the open reader.
func (rs *ReadSeeker) Close() error {
	if rs.r == nil {
		return nil
	}
	err := rs.r.Close()
	rs.r = nil
	return err
}

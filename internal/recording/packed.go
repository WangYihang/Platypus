package recording

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"sort"

	"github.com/klauspost/compress/zstd"

	"github.com/WangYihang/Platypus/internal/objstore"
)

// A packed cast is zstd, so `zstd -d` makes the cast of it. Every frameSize
// bytes of the cast are a frame of their own, which can be read without the
// others. The last frame holds the sizes of all, and programs skip it: this is
// the "seekable format" in the repository of zstd,
// contrib/seekable_format/zstd_seekable_compression_format.md.

const (
	packedEnding = ".zst"

	frameSize = 1 << 20
	// indexHead and indexFoot are what the last frame has around the sizes.
	indexHead = 8
	indexFoot = 9
	indexLine = 8

	skippedFrame = 0x184D2A5E
	seekableMark = 0x8F92EAB1
)

var errNotPacked = errors.New("recording: not a packed cast, or a damaged one")

// writePacked packs cast to to.
func writePacked(to io.Writer, cast io.Reader) error {
	enc, err := zstd.NewWriter(nil, zstd.WithEncoderConcurrency(1), zstd.WithLowerEncoderMem(true),
		zstd.WithWindowSize(frameSize), zstd.WithEncoderLevel(zstd.SpeedBetterCompression))
	if err != nil {
		return err
	}
	plain := make([]byte, frameSize)
	var packed, index []byte
	for {
		n, err := io.ReadFull(cast, plain)
		if n > 0 {
			packed = enc.EncodeAll(plain[:n], packed[:0])
			if _, err := to.Write(packed); err != nil {
				return err
			}
			index = binary.LittleEndian.AppendUint32(index, uint32(len(packed))) //nolint:gosec // G115: about frameSize at most
			index = binary.LittleEndian.AppendUint32(index, uint32(n))           //nolint:gosec // G115: at most frameSize
		}
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			break
		}
		if err != nil {
			return err
		}
	}
	last := binary.LittleEndian.AppendUint32(nil, skippedFrame)
	last = binary.LittleEndian.AppendUint32(last, uint32(len(index)+indexFoot)) //nolint:gosec // G115: 8 bytes for each MB
	last = append(last, index...)
	last = binary.LittleEndian.AppendUint32(last, uint32(len(index)/indexLine)) //nolint:gosec // G115: as above
	last = append(last, 0)                                                      // no checksums here: each frame has its own
	last = binary.LittleEndian.AppendUint32(last, seekableMark)
	_, err = to.Write(last)
	return err
}

func newUnpacker(packed io.Reader) (*zstd.Decoder, error) {
	return zstd.NewReader(packed, zstd.WithDecoderConcurrency(1), zstd.WithDecoderLowmem(true))
}

// unpackedStream is a packed cast from its start to its end.
type unpackedStream struct {
	*zstd.Decoder
	packed io.Closer
}

func newUnpackedStream(packed io.ReadCloser) (io.ReadCloser, error) {
	dec, err := newUnpacker(packed)
	if err != nil {
		return nil, errors.Join(err, packed.Close())
	}
	return &unpackedStream{dec, packed}, nil
}

func (u *unpackedStream) Close() error {
	u.Decoder.Close()
	return u.packed.Close()
}

// unpackedFile reads a packed cast from any place, as if it were the cast.
type unpackedFile struct {
	packed *objstore.ReadSeeker
	dec    *zstd.Decoder
	ends   []int64 // of each frame in the cast
	starts []int64 // of each frame in the packed file, and the end of the last
	at     int64
	open   bool // dec stands at at
}

func openUnpacked(ctx context.Context, store objstore.Store, info objstore.Info) (*unpackedFile, error) {
	u := &unpackedFile{packed: objstore.NewReadSeeker(ctx, store, info.Key, info.Size)}
	err := u.readIndex(info.Size)
	if err == nil {
		u.dec, err = newUnpacker(nil)
	}
	if err != nil {
		return nil, errors.Join(fmt.Errorf("%s: %w", info.Key, err), u.packed.Close())
	}
	return u, nil
}

func (u *unpackedFile) readIndex(size int64) error {
	foot, err := u.readAt(size-indexFoot, indexFoot)
	if err != nil {
		return err
	}
	count := int64(binary.LittleEndian.Uint32(foot))
	begin := size - indexFoot - count*indexLine - indexHead
	if binary.LittleEndian.Uint32(foot[5:]) != seekableMark || foot[4] != 0 || begin < 0 {
		return errNotPacked
	}
	index, err := u.readAt(begin+indexHead, count*indexLine)
	if err != nil {
		return err
	}
	var start, end int64
	u.starts = append(u.starts, 0)
	for ; len(index) > 0; index = index[indexLine:] {
		start += int64(binary.LittleEndian.Uint32(index))
		end += int64(binary.LittleEndian.Uint32(index[4:]))
		u.starts, u.ends = append(u.starts, start), append(u.ends, end)
	}
	if start != begin {
		return errNotPacked
	}
	return nil
}

func (u *unpackedFile) readAt(at, n int64) ([]byte, error) {
	if at < 0 {
		return nil, errNotPacked
	}
	if _, err := u.packed.Seek(at, io.SeekStart); err != nil {
		return nil, err
	}
	b := make([]byte, n)
	_, err := io.ReadFull(u.packed, b)
	return b, err
}

func (u *unpackedFile) size() int64 {
	if len(u.ends) == 0 {
		return 0
	}
	return u.ends[len(u.ends)-1]
}

func (u *unpackedFile) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if u.at >= u.size() {
		return 0, io.EOF
	}
	if !u.open {
		if err := u.openAt(); err != nil {
			return 0, err
		}
	}
	n, err := u.dec.Read(p)
	u.at += int64(n)
	if errors.Is(err, io.EOF) && u.at < u.size() {
		err = io.ErrUnexpectedEOF
	}
	return n, err
}

// openAt goes to the frame that has u.at, and in it to u.at.
func (u *unpackedFile) openAt() error {
	frame := sort.Search(len(u.ends), func(i int) bool { return u.at < u.ends[i] })
	if _, err := u.packed.Seek(u.starts[frame], io.SeekStart); err != nil {
		return err
	}
	frames := io.LimitReader(u.packed, u.starts[len(u.ends)]-u.starts[frame])
	if err := u.dec.Reset(frames); err != nil {
		return err
	}
	before := u.at
	if frame > 0 {
		before -= u.ends[frame-1]
	}
	if _, err := io.CopyN(io.Discard, u.dec, before); err != nil {
		return err
	}
	u.open = true
	return nil
}

// Seek implements io.Seeker.
func (u *unpackedFile) Seek(offset int64, whence int) (int64, error) {
	switch whence {
	case io.SeekCurrent:
		offset += u.at
	case io.SeekEnd:
		offset += u.size()
	}
	if offset < 0 {
		return 0, errors.New("recording: a place before the beginning")
	}
	if offset != u.at {
		u.at, u.open = offset, false
	}
	return offset, nil
}

func (u *unpackedFile) Close() error {
	u.dec.Close()
	return u.packed.Close()
}

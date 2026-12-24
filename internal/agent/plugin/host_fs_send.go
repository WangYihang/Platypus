package plugin

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// The contents of a file past the plugin.
//
// host_fs_read_range with "to_stream" answers the FILE_READ stream that the
// plugin serves, header and range, instead of returning the range: the plugin decides, the
// agent moves the bytes. A range that a plugin reads itself is copied, encoded
// as base64 in JSON and decoded for every 256 KiB, which limits a download to
// some 20 MiB/s, and to 2 where wazero has no compiler.
//
// It is a field and not a function of its own, because a plugin that imports a
// function which the agent lacks does not load there. An agent without it
// ignores the field and returns the first bytes of the range, so the plugin
// tells by "sent" which of them it has.

// fsSendResponse is envelope.Data for a range that was sent. It is there also
// when the sending failed, so that the plugin knows how far it came.
type fsSendResponse struct {
	Sent int64 `json:"sent"`
}

var errNotFileRead = errors.New("stream_not_file_read")

// sendRange answers a FILE_READ from f, which openFSRead checked and opened: the
// header, then the range of req. info is of f itself, so that the size in the
// header and the contents are of the same file whatever its name leads to by
// now. An error without data means that nothing was sent, not even the header.
func (pctx *pluginCtx) sendRange(ctx context.Context, f io.ReadSeeker, info fs.FileInfo, req fsReadRangeRequest) envelope {
	s := pctx.activeStream()
	if s == nil || s.wire == nil || !s.fileRead {
		return failed(errNotFileRead.Error())
	}
	if s.writeClosed.Load() {
		return failed("stream_write_closed")
	}
	if req.Offset < 0 || req.Length < 0 {
		return failed("invalid_range")
	}
	offset := min(req.Offset, info.Size())
	length := info.Size() - offset
	if req.Length > 0 {
		length = min(length, req.Length)
	}
	if length > 0 {
		// The header is the place for a file that cannot be read at all.
		if _, err := f.Read(make([]byte, 1)); err != nil && !errors.Is(err, io.EOF) {
			return failed("read: " + err.Error())
		}
		if _, err := f.Seek(offset, io.SeekStart); err != nil {
			return failed("seek: " + err.Error())
		}
	}
	s.clock.pause()
	moved := true
	defer s.clock.resume(&moved)
	sent := int64(0)
	err := link.WriteFrame(s.wire, &v2pb.FileReadResponse{Size: info.Size(), Mode: posixMode(info.Mode())})
	if err == nil {
		sent, err = sendChunks(ctx, s.wire, f, offset, length)
	}
	env := okData(fsSendResponse{Sent: sent})
	if err != nil {
		env.Ok, env.Error = false, err.Error()
	}
	return env
}

// sendChunks sends length bytes of r, or what there is of them, as the
// FileChunks after the header of a FILE_READ, the last one with eof. After an
// error there is none with eof. offset is where r stands in the file.
//
// A write waits until the server takes the data, or fails when the stream
// ends: DispatchLegacyWasmStream closes it with ctx and with the server.
func sendChunks(ctx context.Context, w io.Writer, r io.Reader, offset, length int64) (sent int64, err error) {
	data := make([]byte, min(length, maxFileReadRangeBytes))
	frame := make([]byte, 4, len(data)+32)
	for {
		if ctx.Err() != nil {
			return sent, context.Cause(ctx)
		}
		n, err := io.ReadFull(r, data[:min(length-sent, int64(len(data)))])
		short := errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
		if err != nil && !short {
			return sent, fmt.Errorf("read: %w", err)
		}
		last := short || sent+int64(n) == length
		frame, err = proto.MarshalOptions{}.MarshalAppend(frame[:4], &v2pb.FileChunk{
			Data: data[:n], Eof: last, SourceBytesSoFar: offset + sent + int64(n),
		})
		if err != nil {
			return sent, fmt.Errorf("encode: %w", err)
		}
		binary.BigEndian.PutUint32(frame, uint32(len(frame)-4)) //nolint:gosec // G115: some 256 KiB
		if _, err := w.Write(frame); err != nil {
			return sent, fmt.Errorf("write: %w", err)
		}
		sent += int64(n)
		if last {
			return sent, nil
		}
	}
}

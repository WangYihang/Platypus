package link

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"slices"
	"testing"
	"testing/iotest"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// WriteFrame / ReadFrame are the smallest wire primitive inside a
// yamux stream: one protobuf message framed with a 4-byte big-endian
// length header. Identical framing idea to internal/protocol, but
// generic over proto.Message so every v2 stream header, request,
// response, and event message can reuse it.

func TestWriteReadFrame_Roundtrip(t *testing.T) {
	in := &v2pb.StreamHeader{
		Type:          v2pb.StreamType_STREAM_TYPE_PROCESS_OPEN,
		Metadata:      []byte("stub metadata"),
		CorrelationId: "corr-1",
	}

	var buf bytes.Buffer
	if err := WriteFrame(&buf, in); err != nil {
		t.Fatalf("WriteFrame: %v", err)
	}

	var out v2pb.StreamHeader
	if err := ReadFrame(&buf, &out); err != nil {
		t.Fatalf("ReadFrame: %v", err)
	}
	if out.Type != in.Type {
		t.Fatalf("Type round-trip: got %v; want %v", out.Type, in.Type)
	}
	if !bytes.Equal(out.Metadata, in.Metadata) {
		t.Fatalf("Metadata round-trip: got %q; want %q", out.Metadata, in.Metadata)
	}
	if out.CorrelationId != in.CorrelationId {
		t.Fatalf("CorrelationId round-trip: got %q; want %q", out.CorrelationId, in.CorrelationId)
	}
}

func TestReadFrame_EOFOnEmptyStream(t *testing.T) {
	var buf bytes.Buffer
	var h v2pb.StreamHeader
	if err := ReadFrame(&buf, &h); !errors.Is(err, io.EOF) {
		t.Fatalf("ReadFrame on empty stream: got %v; want io.EOF", err)
	}
}

func TestReadFrame_UnexpectedEOFAfterHeader(t *testing.T) {
	// Write a 4-byte header that claims a 100-byte body, but supply
	// no body. ReadFrame must signal io.ErrUnexpectedEOF so the
	// caller can close the stream rather than returning partial data.
	buf := bytes.NewBuffer([]byte{0x00, 0x00, 0x00, 0x64}) // 100 bytes
	var h v2pb.StreamHeader
	if err := ReadFrame(buf, &h); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("truncated frame: got %v; want io.ErrUnexpectedEOF", err)
	}
}

func TestReadFrame_EnforcesMaxSize(t *testing.T) {
	// Header claims a body bigger than FrameMaxBytes. Even though the
	// underlying reader could in theory supply those bytes, we refuse
	// on the header alone — attacker-controlled large frames must not
	// get to io.ReadFull'd into RAM.
	//
	// The second length does not fit the int of a 32-bit system.
	for _, oversized := range []uint32{FrameMaxBytes + 1, math.MaxUint32} {
		buf := bytes.NewBuffer(binary.BigEndian.AppendUint32(nil, oversized))
		var h v2pb.StreamHeader
		if err := ReadFrame(buf, &h); !errors.Is(err, ErrFrameTooLarge) {
			t.Errorf("%d bytes: err = %v; want ErrFrameTooLarge", oversized, err)
		}
	}
}

func TestWriteFrame_RejectsOversizedMessage(t *testing.T) {
	// Stuff a metadata blob big enough to push the marshalled size
	// over FrameMaxBytes.
	huge := make([]byte, FrameMaxBytes+16)
	h := &v2pb.StreamHeader{
		Type:     v2pb.StreamType_STREAM_TYPE_RPC,
		Metadata: huge,
	}
	var buf bytes.Buffer
	if err := WriteFrame(&buf, h); !errors.Is(err, ErrFrameTooLarge) {
		t.Fatalf("err = %v; want ErrFrameTooLarge", err)
	}
	if buf.Len() != 0 {
		t.Fatalf("WriteFrame emitted %d bytes despite error", buf.Len())
	}
}

// firstReads notes the sizes a reader is asked for.
type firstReads struct {
	r     io.Reader
	sizes []int
}

func (f *firstReads) Read(p []byte) (int, error) {
	f.sizes = append(f.sizes, len(p))
	return f.r.Read(p)
}

// Room for a frame is made as it arrives, whatever length it announces.
func TestReadFrame_GrowsWithWhatArrives(t *testing.T) {
	const length = FrameMaxBytes
	for _, sent := range []int{0, 10, 40 << 10, 200 << 10} {
		r := &firstReads{r: io.MultiReader(
			bytes.NewReader([]byte{length >> 24, length >> 16 & 0xff, length >> 8 & 0xff, length & 0xff}),
			bytes.NewReader(make([]byte, sent)))}
		if err := ReadFrame(r, &v2pb.StreamHeader{}); !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Fatalf("%d bytes sent: %v", sent, err)
		}
		if most := max(2*sent, 32<<10); slices.Max(r.sizes) > most {
			t.Errorf("%d bytes sent: made room for %d, want at most %d", sent, slices.Max(r.sizes), most)
		}
	}
}

// Frames of every size arrive whole, also in small pieces.
func TestReadFrame_Sizes(t *testing.T) {
	for _, n := range []int{0, 1, 32<<10 - 10, 32 << 10, 64<<10 + 1, 700_000, FrameMaxBytes - 16} {
		in := &v2pb.StreamHeader{Metadata: bytes.Repeat([]byte("ab"), n/2)}
		var buf bytes.Buffer
		if err := WriteFrame(&buf, in); err != nil {
			t.Fatal(err)
		}
		buf.WriteString("next")
		var out v2pb.StreamHeader
		if err := ReadFrame(iotest.HalfReader(&buf), &out); err != nil || !bytes.Equal(out.Metadata, in.Metadata) {
			t.Errorf("%d bytes: got %d, %v", len(in.Metadata), len(out.Metadata), err)
		}
		if buf.String() != "next" {
			t.Errorf("%d bytes: %d bytes left", n, buf.Len())
		}
	}
}

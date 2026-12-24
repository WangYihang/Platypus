package plugin

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// A file that fails while it is read, or that somebody makes longer, is not
// taken for a complete one.
func TestSendChunks_FileThatChanges(t *testing.T) {
	const chunk = maxFileReadRangeBytes
	broken := errors.New("broken disk")
	endless := io.LimitReader(zeros{}, 10*chunk)
	for name, tc := range map[string]struct {
		r    io.Reader
		sent int64
		eof  bool
		err  error
	}{
		"longer":  {endless, 2 * chunk, true, nil},
		"shorter": {io.LimitReader(zeros{}, chunk+5), chunk + 5, true, nil},
		"fails":   {io.MultiReader(io.LimitReader(zeros{}, chunk+5), iotest.ErrReader(broken)), chunk, false, broken},
	} {
		var out bytes.Buffer
		sent, err := sendChunks(t.Context(), &out, tc.r, 7, 2*chunk)
		if sent != tc.sent || !errors.Is(err, tc.err) {
			t.Errorf("%s: sent %d, %v", name, sent, err)
		}
		var n int64
		var c v2pb.FileChunk
		for link.ReadFrame(&out, &c) == nil {
			n += int64(len(c.GetData()))
			if c.GetSourceBytesSoFar() != 7+n {
				t.Errorf("%s: at %d after %d bytes", name, c.GetSourceBytesSoFar(), n)
			}
		}
		if n != tc.sent || c.GetEof() != tc.eof {
			t.Errorf("%s: %d bytes on the wire, eof %v", name, n, c.GetEof())
		}
	}
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) { clear(p); return len(p), nil }

func TestSendRange_ClosedStream(t *testing.T) {
	var out bytes.Buffer
	s := &streamCtx{wire: &out, fileRead: true}
	s.writeClosed.Store(true)
	pctx := &pluginCtx{}
	pctx.setActiveStream(s)
	env := pctx.sendRange(t.Context(), strings.NewReader("content"), fsReadRangeRequest{Length: 7})
	if env.Ok || env.Error != "stream_write_closed" || out.Len() != 0 {
		t.Errorf("%+v, %d bytes", env, out.Len())
	}
}

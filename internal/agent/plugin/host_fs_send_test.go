package plugin

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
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

// The header and the contents agree, however long the file is by the time it is
// read. What cannot be read at all is refused before the header, for the plugin
// to say so in its own.
func TestSendRange(t *testing.T) {
	info := fakeInfo{size: 7}
	for name, tc := range map[string]struct {
		r           io.ReadSeeker
		writeClosed bool
		want        string // the contents
		err         string
	}{
		"same":       {r: strings.NewReader("content"), want: "content"},
		"longer now": {r: strings.NewReader("content and more"), want: "content"},
		"unreadable": {r: brokenFile{}, err: "read: broken disk"},
		"closed":     {r: strings.NewReader("content"), writeClosed: true, err: "stream_write_closed"},
	} {
		var out bytes.Buffer
		s := &streamCtx{wire: &out, fileRead: true}
		s.writeClosed.Store(tc.writeClosed)
		pctx := &pluginCtx{}
		pctx.setActiveStream(s)
		env := pctx.sendRange(t.Context(), tc.r, info, fsReadRangeRequest{Length: 100})
		if tc.err != "" {
			if env.Ok || env.Error != tc.err || env.Data != nil || out.Len() != 0 {
				t.Errorf("%s: %+v, %d bytes", name, env, out.Len())
			}
			continue
		}
		var h v2pb.FileReadResponse
		var c v2pb.FileChunk
		if err := errors.Join(link.ReadFrame(&out, &h), link.ReadFrame(&out, &c)); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if h.GetSize() != 7 || h.GetMode() != 0o640 || string(c.GetData()) != tc.want || !c.GetEof() || !env.Ok {
			t.Errorf("%s: %v, %v, %+v", name, &h, &c, env)
		}
	}
}

type brokenFile struct{ io.Seeker }

func (brokenFile) Read([]byte) (int, error) { return 0, errors.New("broken disk") }

type fakeInfo struct {
	fs.FileInfo
	size int64
}

func (i fakeInfo) Size() int64       { return i.size }
func (i fakeInfo) Mode() fs.FileMode { return 0o640 }

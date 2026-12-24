package recording

import (
	"bufio"
	"bytes"
	"errors"
	"io"
)

// lineStart is more than an event has before its payload.
const lineStart = 32 * 1024

// withoutInput reads a cast file and leaves out what was typed. It keeps the
// header and the lines that are surely output or a new size, so a line it does
// not understand is left out too. A long line passes in pieces.
type withoutInput struct {
	cast    io.Closer
	r       *bufio.Reader
	rest    []byte // of the piece that is being read
	header  bool   // the first line is through
	inLine  bool   // the last piece did not end its line
	showing bool   // the line is one to keep
}

func newWithoutInput(cast io.ReadCloser) io.ReadCloser {
	return &withoutInput{cast: cast, r: bufio.NewReaderSize(cast, lineStart)}
}

func (w *withoutInput) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	for len(w.rest) == 0 {
		if err := w.next(); err != nil {
			return 0, err
		}
	}
	n := copy(p, w.rest)
	w.rest = w.rest[n:]
	return n, nil
}

// next reads a piece, which stays valid until the one after it.
func (w *withoutInput) next() error {
	piece, err := w.r.ReadSlice('\n')
	if len(piece) == 0 {
		return err
	}
	if !w.inLine {
		w.showing = isShown(piece) || !w.header && piece[0] == '{'
		w.header = true
	}
	w.inLine = errors.Is(err, bufio.ErrBufferFull)
	if w.showing {
		w.rest = piece
	}
	if err != nil && !w.inLine && !errors.Is(err, io.EOF) {
		return err
	}
	return nil
}

func (w *withoutInput) Close() error { return w.cast.Close() }

// isShown says whether line starts as an event of output, of a new size, or of
// a gap: [seconds, "o", and so on.
func isShown(line []byte) bool {
	seconds, event, ok := bytes.Cut(line, []byte(","))
	if !ok || !bytes.HasPrefix(seconds, []byte("[")) {
		return false
	}
	event = bytes.TrimLeft(event, " \t")
	return bytes.HasPrefix(event, []byte(`"o"`)) || bytes.HasPrefix(event, []byte(`"r"`)) || bytes.HasPrefix(event, []byte(`"m"`))
}

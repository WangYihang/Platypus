package operations

import (
	"errors"
	"io"
	"testing"
)

type fakeDesktop func() error

func (f fakeDesktop) Run() error { return f() }

type fakeHost struct{ closed, over bool }

func (h *fakeHost) Close() error { h.closed = true; return nil }

func (h *fakeHost) ended() error {
	if h.closed {
		return errors.New("closed too early")
	}
	return io.EOF
}

// A recording ends also when showing the desktop panics, after the connection to
// the host, as the shutdown would wait for it.
func TestDesktopIsOverAfterAPanic(t *testing.T) {
	left := errors.New("left")
	for what, c := range map[string]struct {
		run  fakeDesktop
		want error
	}{
		"an end":  {func() error { return left }, left},
		"a panic": {func() error { panic("bad picture") }, errCrashed},
	} {
		h := &fakeHost{}
		var got error
		func() {
			defer func() { _ = recover() }()
			err, ended := runToTheEnd(c.run, h, func(err error) { got, h.over = err, h.closed })
			if !errors.Is(err, left) || !errors.Is(ended, io.EOF) {
				t.Errorf("%s: %v, %v", what, err, ended)
			}
		}()
		if !h.over || !errors.Is(got, c.want) {
			t.Errorf("%s: over with %v, after the connection: %v", what, got, h.over)
		}
	}
}

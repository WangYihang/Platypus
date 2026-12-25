package rdp

import (
	"errors"
	"io"
	"testing"
)

// How Windows ends a desktop, and what the page and the recording get to know.
func TestEnds(t *testing.T) {
	number := func(code int) []byte { return onChannel(mcsFromDesktop, shared(dataEnd, 0, le32(code))) }
	for _, c := range []struct {
		name string
		sent []byte
		want error // nil: it goes on
	}{
		{"no reason yet", number(0), nil},
		{"tsdiscon by somebody else", number(1), &End{"disconnected_by_admin"}},
		{"logoff by somebody else", number(2), &End{"signed_out_by_admin"}},
		{"idle", number(3), &End{"idle"}},
		{"time over", number(4), &End{"time_over"}},
		{"another connection", number(5), &End{"taken_over"}},
		{"no right", number(9), &Refusal{RefusedNotAllowed}},
		{"tsdiscon", number(0xb), &End{"disconnected"}},
		{"logoff", number(0xc), &End{"signed_out"}},
		{"shutdown", number(0x19), &End{"shutdown"}},
		{"restart", number(0x1a), &End{"restart"}},
		{"a number without a sentence", number(0x112f), &End{"0x112f"}},
		{"only the end, reason 1", tpkt(dataHead, []byte{0x20, 0x80}), &End{}},
		{"only the end, reason 3", tpkt(dataHead, []byte{0x21, 0x80}), &End{}},
		{"only the end, reason 4", tpkt(dataHead, []byte{0x22, 0}), &End{}},
		{"cut off", onChannel(mcsFromDesktop, shared(dataEnd, 0, []byte{1})), errShort},
	} {
		for _, recorded := range []bool{true, false} {
			s := NewSession(endless{nil, io.Discard}, nil, nil)
			if recorded {
				s.Record(&watcher{t: t})
			}
			s.fromD = bufReader(c.sent)
			want := c.want
			if want == nil {
				want = io.EOF
			}
			if got := s.fromDesktop(); got.Error() != want.Error() || errors.As(want, new(*End)) != errors.As(got, new(*End)) {
				t.Errorf("%s, recorded %t: %v, want %v", c.name, recorded, got, want)
			}
		}
	}
}

// Keys that come all at once reach the desktop one after the other, and a message
// with many is refused.
func TestManyKeys(t *testing.T) {
	s := NewSession(nil, nil, nil)
	many := append([]byte{0, 35, 16}, make([]byte, 32)...)
	f, err := readFrame(bufReader(many), browserSide)
	must(t, err)
	if err := s.input(f); err == nil {
		t.Error("16 events in one message passed")
	}
}

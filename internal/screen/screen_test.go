package screen

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

const vim = "$ vim a.txt\r\n\x1b[?1049h\x1b[?1h\x1b[?2004h\x1b[1;23r\x1b[1;1H\x1b[1;34m  1 \x1b[m主机 web-01\x1b[24;1H\x1b[7m a.txt \x1b[m\x1b[1;5H"

// Cut at any byte, a browser that gets the screen and then the rest shows what
// one shows that was there all the time.
func TestDrawGoesOnFromAnyByte(t *testing.T) {
	all := []byte(vim + "\x1b[2;1H\x1b[32m+ é✓\x1b[m\x1b[23;1H\r\nscrolled\x1b[?1049l\x1b[?1l$ exit\r\n")
	want := drawn(t, all)
	for cut := range all {
		s := of(t, all[:cut])
		if got := drawn(t, s.Draw(true), all[cut:]); got != want {
			t.Fatalf("cut after %q:\n got %q\nwant %q", all[:cut], got, want)
		}
	}
}

func TestDrawHasTheLinesAbove(t *testing.T) {
	var out bytes.Buffer
	for i := range 40000 {
		fmt.Fprintf(&out, "line %d\r\n", i)
	}
	s := of(t, out.Bytes())
	got := string(s.Draw(true))
	if n := len(got); n < maxAbove/2 || n > 2*maxAbove {
		t.Errorf("%d bytes are drawn", n)
	}
	if !strings.Contains(got, "line 39900\r\n") || strings.Contains(got, "line 1\r\n") {
		t.Error("it has not the last lines")
	}
	if strings.Contains(string(s.Draw(false)), "line 39900") {
		t.Error("a guest sees what scrolled out")
	}
}

// From a laptop to a phone and back, while vim is open: nothing of the shell's
// line is lost.
func TestResizeWrapsLines(t *testing.T) {
	long := "echo " + strings.Repeat("0123456789", 7)
	s := of(t, []byte(long+"\r\n$ vim\x1b[?1049h"))
	s.Resize(48, 20)
	s.Resize(80, 24)
	_, _ = s.Write([]byte("\x1b[?1049l"))
	if got := strings.Join(strings.Fields(drawn(t, s.Draw(true))), ""); !strings.Contains(got, "echo"+strings.Repeat("0123456789", 4)) {
		t.Errorf("got %q", got)
	}
}

func TestAnswersWhoAsks(t *testing.T) {
	said := make(chan []byte, 1)
	s := New(80, 24, func(p []byte) { said <- p })
	defer s.Close()
	_, _ = s.Write([]byte("ab\x1b[6n"))
	if got := string(<-said); got != "\x1b[1;3R" {
		t.Errorf("the cursor is at %q", got)
	}
}

func of(t *testing.T, out ...[]byte) *Screen {
	s := New(80, 24, nil)
	t.Cleanup(func() { _ = s.Close() })
	for _, p := range out {
		if _, err := s.Write(p); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

func drawn(t *testing.T, out ...[]byte) string { return string(of(t, out...).Draw(false)) }

package screen

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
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

// What a host prints neither fills the memory of the server nor keeps it busy,
// and no text of it is typed into the shell.
func TestHostileOutput(t *testing.T) {
	said := make(chan []byte, 100)
	s := New(1<<30, 1<<30, func(p []byte) { said <- p })
	defer s.Close()
	began := time.Now()
	for _, p := range []string{
		"a\x1b[2147483647b", "a\x1b[999999999b", strings.Repeat("e\u200d", 1<<18),
		"\x1bPq" + strings.Repeat("!9999999~-", 1000) + "\x1b\\",
		"\x1b]8;;http://" + strings.Repeat("x", 1<<16) + "\x07" + strings.Repeat("link", 1000) + "\x1b]8;;\x07",
		"\x1b]0;rm -rf ~\r\x07\x1b[21t\x1bP$q\"p\x1b\\\x1b[?2026h", "\x1b[2;2Hstill\x1b[6n",
	} {
		_, _ = s.Write([]byte(p))
	}
	if took := time.Since(began); took > 10*time.Second {
		t.Errorf("it took %v", took)
	}
	for p := range said {
		if string(p) == "\x1b[2;7R" {
			break
		}
		if !harmless.Match(p) {
			t.Errorf("it says %q", p)
		}
	}
	if d := s.Draw(true); len(d) > 4<<20 || !bytes.Contains(d, []byte("still")) {
		t.Errorf("%d bytes are drawn", len(d))
	}
}

// A bug of the emulator costs the screen, not the shell.
func TestPanicOfTheEmulator(t *testing.T) {
	s := of(t, []byte("before"))
	s.vt.RegisterCsiHandler('y', func(ansi.Params) bool { panic("bug") })
	_, _ = s.Write([]byte("\x1b[1y"))
	_, _ = s.Write([]byte("after"))
	if got := string(s.Draw(false)); !strings.Contains(got, "after") || strings.Contains(got, "before") {
		t.Errorf("got %q", got)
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

func TestTitle(t *testing.T) {
	s := New(80, 24, nil)
	defer func() { _ = s.Close() }()
	_, _ = s.Write([]byte("\x1b]0;~/src\a\x1b]1;icon\a\x1b]2; make\u202e \u0085release \x1b\\"))
	if s.Title() != "make release" {
		t.Errorf("title = %q", s.Title())
	}
	_, _ = s.Write([]byte("\x1b]2;" + strings.Repeat("é", maxTitle+1) + "\a"))
	if s.Title() != strings.Repeat("é", maxTitle) {
		t.Errorf("a long one = %q", s.Title())
	}
}

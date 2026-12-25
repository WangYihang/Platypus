package rfb

import (
	"bytes"
	"errors"
	"io"
	"net"
	"testing"
	"testing/synctest"
	"time"
)

// watching runs a recorded session in the time of synctest. The ends are those
// of the browser and of the desktop.
func watching(t *testing.T, f func(browser, desktop net.Conn, over <-chan error)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		b, browser := net.Pipe()
		d, desktop := net.Pipe()
		s := NewSession(b, d, false)
		s.screen = Screen{4, 2}
		s.Record(&kept{})
		over := make(chan error, 1)
		go func() { over <- s.Run(); _ = errors.Join(b.Close(), d.Close()) }()
		f(browser, desktop, over)
		_ = errors.Join(browser.Close(), desktop.Close())
	})
}

func gets(t *testing.T, c net.Conn, want ...byte) {
	t.Helper()
	got := make([]byte, len(want))
	_ = c.SetReadDeadline(time.Now().Add(10 * time.Minute))
	if _, err := io.ReadFull(c, got); err != nil || !bytes.Equal(got, want) {
		t.Fatalf("got % x (%v), want % x", got, err, want)
	}
}

func puts(t *testing.T, c net.Conn, msg ...byte) {
	t.Helper()
	if _, err := c.Write(msg); err != nil {
		t.Error(err)
	}
}

var pressA = []byte{msgKey, 1, 0, 0, 0, 0, 0, 'a'}

// A browser that asks for a corner, or for nothing, has all recorded.
func TestInputHasPictures(t *testing.T) {
	watching(t, func(browser, desktop net.Conn, _ <-chan error) {
		puts(t, browser, append([]byte{msgRequest, 1}, be16(3, 1, 1, 1)...)...)
		gets(t, desktop, append([]byte{msgRequest, 1}, be16(0, 0, 4, 2)...)...)

		puts(t, browser, pressA...)
		gets(t, desktop, pressA...)
		begin := time.Now()
		gets(t, desktop, append([]byte{msgRequest, 1}, be16(0, 0, 4, 2)...)...)
		if d := time.Since(begin); d > stillFor+time.Second {
			t.Error("asked after", d)
		}

		// With an answer after the input, nothing more is asked.
		answer := updateOf(rectangle(0, 0, 1, 1, encRaw, 1, 2, 3, 4))
		go puts(t, desktop, answer...)
		gets(t, browser, answer...)
		time.Sleep(10 * stillFor)

		// Continuous updates have an area of their own, also after a new size.
		puts(t, browser, append([]byte{msgContinuous, 1}, be16(0, 0, 1, 1)...)...)
		gets(t, desktop, append([]byte{msgContinuous, 1}, be16(0, 0, 4, 2)...)...)
		size := updateOf(rectangle(0, 0, 8, 6, encDesktopSize))
		go puts(t, desktop, size...)
		gets(t, desktop, append([]byte{msgContinuous, 1}, be16(0, 0, 8, 6)...)...)
		gets(t, browser, size...)
	})
}

// Input waits for a browser that takes no pictures, also after a laptop has slept,
// and then ends it.
func TestInputWaitsForTheBrowser(t *testing.T) {
	picture := updateOf(rectangle(0, 0, 1, 1, encRaw, 1, 2, 3, 4))
	watching(t, func(browser, desktop net.Conn, _ <-chan error) {
		puts(t, desktop, picture...)
		time.Sleep(stillFor + time.Second)
		puts(t, browser, pressA...)
		go func() { time.Sleep(4 * time.Minute); gets(t, browser, picture...) }()
		begin := time.Now()
		gets(t, desktop, pressA...)
		if d := time.Since(begin); d != 4*time.Minute {
			t.Error("the key waited", d)
		}
	})
	watching(t, func(browser, desktop net.Conn, over <-chan error) {
		puts(t, desktop, picture...)
		time.Sleep(stillFor + time.Second)
		puts(t, browser, pressA...)
		var bad *Error
		if err := <-over; !errors.As(err, &bad) || bad.msg != "the browser takes no pictures" {
			t.Error(err)
		}
	})
}

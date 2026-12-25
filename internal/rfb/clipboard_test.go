package rfb

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"slices"
	"testing"
	"testing/synctest"

	"github.com/klauspost/compress/zlib"
)

func extendedCut(kind byte, flags uint32, body []byte) []byte {
	msg := append([]byte{kind, 0, 0, 0}, be32(int32(-4-len(body)))...)
	return append(binary.BigEndian.AppendUint32(msg, flags), body...)
}

func providedText(s string) []byte {
	var b bytes.Buffer
	z := zlib.NewWriter(&b)
	_, _ = z.Write(text(s + "\x00"))
	_ = z.Close()
	return extendedCut(msgCutText, cutProvide|cutText, b.Bytes())
}

var (
	knowsAll = extendedCut(fromCutText, cutCaps|cutRequest|cutNotify|cutProvide|cutText, be32(0))
	asksText = extendedCut(fromCutText, cutRequest|cutText, nil)
)

// guestAt has a session with a guest who may act.
func guestAt() (s *Session, browser, desktop *buffers, r *kept) {
	browser, desktop, r = &buffers{}, &buffers{}, &kept{}
	s = NewSession(browser, desktop, true)
	_ = s.LetGuest(true, r)
	return s, browser, desktop, r
}

// The desktop gets the text of whoever pasted last when it asks.
func TestGuestPastesUnicode(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, browser, desktop, r := guestAt()
		sent := func(what string, want []byte) {
			t.Helper()
			synctest.Wait()
			if got := desktop.out.Bytes(); !bytes.Equal(got, want) {
				t.Errorf("%s: the desktop got % x, want % x", what, got, want)
			}
			desktop.out.Reset()
		}
		shown := func(what string, in, want []byte) {
			t.Helper()
			browser.out.Reset()
			_ = s.fromDesktop(bytes.NewReader(in))
			if got := browser.out.Bytes(); !bytes.Equal(got, want) {
				t.Errorf("%s: the owner got % x, want % x", what, got, want)
			}
		}
		msg := providedText("你好")
		_ = s.Guest(msg)
		sent("before the desktop said that it knows the form", nil)
		shown("what the desktop knows", knowsAll, knowsAll)
		shown("a question for the owner", asksText, asksText)
		sent("nobody pasted", nil)
		_ = s.Guest(msg)
		sent("the guest pasted", announceText)
		shown("a question for the guest", asksText, nil)
		sent("the answer", msg)
		if !slices.Equal(r.events, []string{`paste "你好"`}) {
			t.Errorf("recorded %q", r.events)
		}
		_ = s.passOwner(announceText)
		sent("the owner pasted", announceText)
		shown("a question for the owner again", asksText, asksText)
		_ = s.Guest(msg)
		s.StopClipboard()
		desktop.out.Reset()
		shown("switched off", asksText, nil)
		sent("switched off", nil)
	})
}

// FuzzGuest: whatever a guest sends, the desktop gets whole messages with input,
// and of the extended clipboard only that there is a text.
func FuzzGuest(f *testing.F) {
	f.Add(pressA, true)
	f.Add(slices.Concat(providedText("你好"), pressA), true)
	f.Add(providedText("a"), false)
	f.Add(append([]byte{msgCutText, 0, 0, 0}, text("secret")...), false)
	f.Fuzz(func(t *testing.T, in []byte, unicode bool) {
		s, _, desktop, _ := guestAt()
		s.unicode.Store(unicode)
		_ = s.Guest(in)
		out := bufio.NewReader(&desktop.out)
		for {
			if _, err := out.Peek(1); err != nil {
				break
			}
			msg, err := readBrowserMessage(out)
			if err != nil || !isInput(msg[0]) {
				t.Fatalf("% x, %v", msg, err)
			}
			if msg[0] == msgCutText && msg[4] >= 0x80 && (!unicode || !bytes.Equal(msg, announceText)) {
				t.Fatalf("% x", msg)
			}
		}
		if cut := s.guestCut.Load(); cut != nil {
			if _, err := unpackText((*cut)[12:]); err != nil {
				t.Fatal(err)
			}
		}
	})
}

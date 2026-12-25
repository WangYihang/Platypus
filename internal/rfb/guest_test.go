package rfb

import (
	"bytes"
	"encoding/binary"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/klauspost/compress/zstd"
)

func pointer(x, y int, buttons byte) []byte {
	return append([]byte{msgPointer, buttons}, be16(x, y)...)
}

// One acts at a time, the owner comes first, and nothing stays down.
func TestTurns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		desktop := &buffers{}
		s := NewSession(&buffers{}, desktop, false)
		s.screen = Screen{100, 100}
		mine, theirs := &kept{}, &kept{}
		s.Record(mine)
		owner := func(msg []byte) {
			t.Helper()
			if err := s.passOwner(msg); err != nil {
				t.Fatal(err)
			}
		}
		guest := func(msgs ...[]byte) {
			t.Helper()
			if err := s.Guest(slices.Concat(msgs...)); err != nil {
				t.Fatal(err)
			}
		}
		sent := func(what string, want ...[]byte) {
			t.Helper()
			if got := desktop.out.Bytes(); !bytes.Equal(got, slices.Concat(want...)) {
				t.Errorf("%s: % x, want % x", what, got, slices.Concat(want...))
			}
			desktop.out.Reset()
		}
		releaseA := []byte{msgKey, 0, 0, 0, 0, 0, 0, 'a'}

		guest(pressA)
		sent("not let")
		_ = s.LetGuest(true, theirs)
		guest(encodings(encRaw), s.widest(), pressA, pointer(5, 6, 1))
		sent("only input", pressA, pointer(5, 6, 1))
		owner(pointer(9, 9, 0))
		sent("the owner's mouse while the guest acts")
		owner([]byte{msgKey, 1, 0, 0, 0, 0, 0, 'b'})
		sent("the owner takes over", releaseA, pointer(5, 6, 0), []byte{msgKey, 1, 0, 0, 0, 0, 0, 'b'})
		time.Sleep(time.Minute)
		guest(pressA)
		sent("while the owner holds a key")
		owner([]byte{msgKey, 0, 0, 0, 0, 0, 0, 'b'})
		time.Sleep(ownerRests - time.Millisecond)
		guest(pressA)
		sent("too early", []byte{msgKey, 0, 0, 0, 0, 0, 0, 'b'})
		owner(pointer(1, 1, 0))
		time.Sleep(time.Millisecond)
		guest(pressA)
		sent("after 2 s, which a move does not change", pointer(1, 1, 0), pressA)
		_ = s.LetGuest(false, nil)
		guest(pressA)
		sent("taken back", releaseA)

		if want := []string{
			`key true 0x61 0x0 "a"`, "pointer 5 6 0b1", `key false 0x61 0x0 "a"`, "pointer 5 6 0b0",
			`key true 0x61 0x0 "a"`, `key false 0x61 0x0 "a"`,
		}; !slices.Equal(theirs.events, want) {
			t.Errorf("recorded %q", theirs.events)
		}
		if want := []string{`key true 0x62 0x0 "b"`, `key false 0x62 0x0 "b"`, "pointer 1 1 0b0"}; !slices.Equal(mine.events, want) {
			t.Errorf("recorded %q", mine.events)
		}
		if s.Guest([]byte{77}) == nil {
			t.Error("an unknown message passed")
		}
	})
}

func (s *Session) widest() []byte { return fullRequest(s.screen) }

// crowd keeps what a feed gives.
type crowd struct {
	mu    sync.Mutex
	there bool
	got   []string
	lost  int
}

func (c *crowd) Watching() bool { return c.there }
func (c *crowd) Lost()          { c.lost++ }
func (c *crowd) Pictures(packed []byte, full bool) {
	z, _ := zstd.NewReader(nil)
	defer z.Close()
	plain, _ := z.DecodeAll(packed, nil)
	text := ""
	for len(plain) > 0 {
		n := binary.LittleEndian.Uint32(plain)
		text += string(plain[4:4+n]) + " "
		plain = plain[4+n:]
	}
	if full {
		text += "full"
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.got = append(c.got, text)
}

func TestFeed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, file := &crowd{}, &kept{}
		f := NewFeed(c)
		f.most = 30
		r := Share(file, f, func(int, int) {})
		update := func(full bool, msgs ...string) {
			r.BeginUpdate([]byte("size"))
			for _, m := range msgs {
				r.Picture([]byte(m))
			}
			r.EndUpdate(full)
		}
		update(true, "nobody")
		c.there = true
		update(true, "one", "two")
		update(false)
		update(false, "three")
		synctest.Wait()
		update(false, "that is too long for it", "the end of it")
		synctest.Wait()
		if want := []string{"size one two full", "three "}; !slices.Equal(c.got, want) || c.lost != 1 {
			t.Errorf("%q, %d lost", c.got, c.lost)
		}
		if n := len(file.pictures); n != 5 {
			t.Errorf("the file has %d updates", n)
		}
		f.Close()
	})
}

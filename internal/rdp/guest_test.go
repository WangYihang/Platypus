package rdp

import (
	"bytes"
	"errors"
	"io"
	"net"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/WangYihang/Platypus/internal/rfb"
)

// Whoever's turn ends has nothing left down on the host, and the recording says so.
func TestAGuestLetsGo(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		desktop, inside := net.Pipe()
		page, _ := net.Pipe()
		s := NewSession(page, nil, "", nil)
		s.inside = inside
		s.Record(&typist{watcher: &watcher{t: t}})
		guest := &typist{watcher: &watcher{t: t}}
		got := make(chan []byte, 10)
		go func() {
			for {
				b := make([]byte, 100)
				n, err := desktop.Read(b)
				if err != nil {
					return
				}
				got <- b[:n]
			}
		}()
		ctrl, press := []byte{4, 4, 0, 0x1d}, slices.Concat([]byte{4, 9, 1 << 5}, le16(0x9000, 10, 20))
		must(t, s.Guest(ctrl)) // was not let
		must(t, s.LetGuest(true, guest))
		must(t, s.Guest(slices.Concat(ctrl, press)))
		same(t, ctrl, <-got)
		same(t, press, <-got)

		owner := []byte{4, 4, 0, 0x1e} // the key A
		s.fromB = bufReader(owner)
		same(t, io.EOF, s.fromBrowser())
		same(t, []byte{4, 4, 1, 0x1d}, <-got)
		same(t, slices.Concat([]byte{4, 9, 1 << 5}, le16(0x1000, 10, 20)), <-got)
		same(t, owner, <-got)
		time.Sleep(time.Minute)
		must(t, s.Guest(ctrl)) // the owner holds A
		s.fromB = bufReader([]byte{4, 4, 1, 0x1e})
		same(t, io.EOF, s.fromBrowser())
		<-got
		must(t, s.Guest(ctrl)) // too early
		time.Sleep(3 * time.Second)
		must(t, s.Guest(ctrl))
		same(t, ctrl, <-got)
		must(t, s.LetGuest(false, nil))
		same(t, []byte{4, 4, 1, 0x1d}, <-got)
		synctest.Wait()
		same(t, 0, len(got))
		same(t, []string{
			`true ffe3 1d ""`, "10,20 1", `false ffe3 1d ""`, "10,20 0", `true ffe3 1d ""`, `false ffe3 1d ""`,
		}, guest.lines)
		if s.Guest(tpkt([]byte{2, 0xf0, 0x80, mcsJoin})) == nil {
			t.Error("a guest sent more than input")
		}
		_ = desktop.Close()
	})
}

// A guest who joins a desktop where nothing moves gets a full picture.
func TestAskFull(t *testing.T) {
	s := NewSession(nil, nil, "", nil)
	w := &watcher{t: t}
	s.Record(w)
	must(t, s.updates.screen.resize(rfb.Screen{Width: 40, Height: 40}))
	s.updates.screen.record()
	s.updates.screen.record()
	same(t, 1, len(w.full))
	must(t, s.AskFull())
	s.updates.screen.record()
	same(t, 2, len(w.full))
	same(t, true, w.full[1])
}

// What a guest sends in one piece is little, as the owner may want to end their turn.
func TestAGuestSendsLittleAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		page, _ := net.Pipe()
		s := NewSession(page, nil, "", nil)
		s.inside = buffer{}
		must(t, s.LetGuest(true, &typist{watcher: &watcher{t: t}}))
		events := []byte{15 << 2, 32}
		for range 15 {
			events = append(events, 0, 0x1e)
		}
		began := time.Now()
		must(t, s.Guest(bytes.Repeat(events, rfb.GuestAtOnce)))
		if took := time.Since(began); took != time.Second {
			t.Errorf("120 keys took %v", took)
		}
		if err := s.Guest(bytes.Repeat(events, rfb.GuestAtOnce+1)); !errors.Is(err, rfb.ErrManyAtOnce) {
			t.Error(err)
		}
	})
}

type buffer struct{ net.Conn }

func (buffer) Write(p []byte) (int, error) { return len(p), nil }

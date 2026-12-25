package share

import (
	"bytes"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// desktop writes down when it is asked for a full picture, and whose turn it is.
type desktop struct {
	mu    sync.Mutex
	begun time.Time
	asked []time.Duration
	turns []string
	stream
}

func (d *desktop) Begin(*Guest) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.asked = append(d.asked, time.Since(d.begun))
}

// askedSince returns when it was asked since the last call.
func (d *desktop) askedSince() []time.Duration {
	d.mu.Lock()
	defer d.mu.Unlock()
	asked := d.asked
	d.asked = nil
	return asked
}

func (d *desktop) Typing(name string, may bool) {
	if may {
		d.turns = append(d.turns, name)
	} else {
		d.turns = append(d.turns, "-"+name)
	}
}

func openDesktop() (*Share, *desktop, *Owner) {
	d := &desktop{begun: time.Now()}
	s := NewHub().Open(Config{About: func() any { return nil }, ID: "x", Stream: d, InPictures: true, Toggled: func(bool) {}})
	o := s.Attach()
	o.Share(true)
	return s, d, o
}

// A guest begins with a full picture. Who is behind misses some, and goes on with
// the next full one; nobody waits, and the others miss nothing.
func TestPictures(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, d, _ := openDesktop()
		fast, slow := join(t, s, &person{name: "fast"}), join(t, s, &person{name: "slow"})
		s.Pictures([]byte("no use "), false)
		time.Sleep(5500 * time.Millisecond)
		if asked := d.askedSince(); !slices.Equal(asked, []time.Duration{0, time.Second, 5 * time.Second}) {
			t.Errorf("asked after %v", asked)
		}
		huge := strings.Repeat("F", maxPictures+1) // one always fits, and leaves room for the state
		s.Pictures([]byte(huge), true)
		s.Point(false, 3, 4)
		if out, _, ended := read(fast.queue); out != huge || ended != "" {
			t.Errorf("%d bytes, ended %q", len(out), ended)
		}
		s.Pictures([]byte("a"), false)
		s.Pictures([]byte("b"), false)
		if out, _, _ := read(slow.queue); out != "" {
			t.Errorf("who is behind gets %d bytes", len(out))
		}
		s.Pictures([]byte("full"), true)
		s.Pictures([]byte("c"), false)
		if out, _, _ := read(slow.queue); out != "fullc" {
			t.Errorf("and then %q", out)
		}
		if out, _, _ := read(fast.queue); out != "abfullc" {
			t.Errorf("the other gets %q", out)
		}
		d.askedSince()
		s.Lost()
		s.Pictures([]byte("d"), false)
		if out, _, _ := read(fast.queue); out != "" {
			t.Errorf("after a loss %q", out)
		}
		time.Sleep(11 * time.Second)
		if len(d.askedSince()) == 0 {
			t.Error("nobody asked for a full one")
		}
		s.Close()
		time.Sleep(time.Hour) // nothing goes on
	})
}

// Each turn ends before the next begins, also if the access was checked slowly.
func TestTurnsAreInOrder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, d, o := openDesktop()
		slow, bo := join(t, s, &person{name: "slow", slow: time.Second}), join(t, s, &person{name: "bo"})
		slow.Ask()
		bo.Ask()
		go o.Allow(slow.id)
		synctest.Wait()
		o.Allow(bo.id)
		time.Sleep(2 * time.Second)
		_ = slow.Input([]byte("no"))
		_ = bo.Input([]byte("yes"))
		s.Point(true, 1, 2)
		if _, all, _ := read(o.queue); !strings.Contains(all, `"typing":2`) {
			t.Error("the owner reads", all)
		}
		bo.Leave()
		if got := strings.Join(d.turns, " ") + " " + d.typed.String(); got != "bo -bo bo:yes " {
			t.Error(got)
		}
		s.Close()
		time.Sleep(time.Hour) // nothing goes on
	})
}

// A guest who types as soon as they are told that they may loses nothing.
func TestTheFirstKeysArrive(t *testing.T) {
	for range 300 {
		s, d, o := openDesktop()
		g, err := s.Join(&person{name: "bo"}, false)
		if err != nil {
			t.Fatal(err)
		}
		g.Ask()
		go o.Allow(g.id)
		for told := false; !told; {
			m, _, ok := g.Next(t.Context())
			if !ok {
				t.Fatal("the page ended")
			}
			told = bytes.Contains(m.Data, []byte(`"you":"types"`))
		}
		_ = g.Input([]byte("x"))
		if got := d.typed.String(); got != "bo:x " {
			t.Fatalf("%q arrived", got)
		}
		s.Close()
	}
}

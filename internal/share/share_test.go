package share

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// person may type unless no is set, and until lose.
type person struct {
	name   string
	barred bool
	no     error
	slow   time.Duration // of the check
	lose   context.CancelFunc
	ended  []string
}

func (p *person) Name() string { return p.name }
func (p *person) Barred() bool { return p.barred }

func (p *person) BeginTyping() (context.Context, func(), error) {
	time.Sleep(p.slow)
	if p.no != nil {
		return nil, nil, p.no
	}
	ctx, cancel := context.WithCancel(context.Background())
	p.lose = cancel
	return ctx, cancel, nil
}

func (p *person) TypingEnded(took time.Duration, n int64, why string) {
	p.ended = append(p.ended, fmt.Sprintf("%s %d %s", took, n, why))
}

// stream shows "screen" to each guest and writes down what is typed.
type stream struct{ typed bytes.Buffer }

func (*stream) Begin(g *Guest) { g.From(); g.Start([]byte("screen")) }
func (s *stream) Input(name string, p []byte) error {
	fmt.Fprintf(&s.typed, "%s:%s ", name, p)
	return nil
}

func open(t *testing.T) (*Share, *stream, *Owner) {
	t.Helper()
	st := &stream{}
	s := NewHub().Open(Config{ID: "x", About: func() any { return "about" }, Stream: st, Toggled: func(bool) {}})
	o := s.Attach()
	o.Share(true)
	return s, st, o
}

func join(t *testing.T, s *Share, p Person) *Guest {
	t.Helper()
	g, err := s.Join(p, false)
	if err != nil {
		t.Fatal(err)
	}
	synctest.Wait()
	return g
}

// read empties a queue: the output, the last state and why it ended.
func read(q *queue) (output, state, ended string) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for {
		m, why, ok := q.Next(ctx)
		switch {
		case !ok:
			return output, state, why
		case !m.Text:
			output += string(m.Data)
		case strings.Contains(string(m.Data), `"state"`):
			state = string(m.Data)
		}
	}
}

func you(t *testing.T, g *Guest) guestState {
	t.Helper()
	_, s, _ := read(g.queue)
	var st guestState
	if err := json.Unmarshal([]byte(s), &st); err != nil {
		t.Fatalf("%q: %v", s, err)
	}
	return st
}

func TestAskAllowAndTakeBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, st, o := open(t)
		lina, bo := &person{name: "lina"}, &person{name: "bo"}
		g, other := join(t, s, lina), join(t, s, bo)
		_ = g.Input([]byte("early"))
		o.Allow(g.id) // did not ask
		_ = g.Input([]byte("early"))
		g.Ask()
		other.Ask()
		if _, state, _ := read(o.queue); state != `{"type":"state","shared":true,"guests":[{"id":1,"name":"lina","asks":true},{"id":2,"name":"bo","asks":true}]}` {
			t.Error("the owner reads", state)
		}
		o.Allow(g.id)
		if got := you(t, g); got.You != "types" {
			t.Errorf("lina reads %+v", got)
		}
		if got := you(t, other); got.You != "asks" || got.Typing != "lina" {
			t.Errorf("bo reads %+v", got)
		}
		_ = g.Input([]byte("ls"))
		_ = other.Input([]byte("no"))
		time.Sleep(time.Minute)
		o.TakeBack()
		_ = g.Input([]byte("late"))
		if got := you(t, g); got.You != "looks" || got.Last != TakenBack || got.Typing != "" {
			t.Errorf("lina reads %+v", got)
		}
		if got := st.typed.String(); got != "lina:ls " {
			t.Errorf("typed %q", got)
		}
		if got := fmt.Sprint(lina.ended, bo.ended); got != "[1m0s 2 taken_back] []" {
			t.Error(got)
		}
	})
}

// Whatever ends the right to type, the next key is dropped.
func TestTypingEnds(t *testing.T) {
	for why, end := range map[string]func(*Share, *Owner, *Guest, *person){
		TakenBack: func(_ *Share, o *Owner, _ *Guest, _ *person) { o.Share(false) },
		OwnerAway: func(_ *Share, o *Owner, _ *Guest, _ *person) { o.Leave() },
		NoAccess:  func(_ *Share, _ *Owner, _ *Guest, p *person) { p.lose(); synctest.Wait() },
		Stopped:   func(_ *Share, _ *Owner, g *Guest, _ *person) { g.Leave() },
		Ended:     func(s *Share, _ *Owner, _ *Guest, _ *person) { s.Close() },
		Replaced: func(s *Share, o *Owner, _ *Guest, _ *person) {
			g, _ := s.Join(&person{name: "bo"}, false)
			g.Ask()
			o.Allow(g.id)
		},
	} {
		synctest.Test(t, func(t *testing.T) {
			s, st, o := open(t)
			lina := &person{name: "lina"}
			g := join(t, s, lina)
			g.Ask()
			o.Allow(g.id)
			end(s, o, g, lina)
			_ = g.Input([]byte("late"))
			if st.typed.Len() != 0 || fmt.Sprint(lina.ended) != "[0s 0 "+why+"]" {
				t.Errorf("%s: %q, %v", why, st.typed.String(), lina.ended)
			}
		})
	}
}

// turns is a stream that writes down whose turn it is, and what happens then.
type turns struct {
	stream
	during func()
}

func (s *turns) Typing(name string, may bool) {
	fmt.Fprintf(&s.typed, "%s=%v ", name, may)
	if may {
		s.during()
	}
}

// Whoever reads that they may act can act at once, so the turn begins before. If
// it is taken back in between, it ends too.
func TestTheTurnBeginsBeforeTheGuestReadsIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, _, o := open(t)
		lina := &person{name: "lina"}
		g := join(t, s, lina)
		st := &turns{during: func() {
			if got := you(t, g); got.You == "types" {
				t.Errorf("before the turn lina reads %+v", got)
			}
		}}
		s.Stream = st
		g.Ask()
		o.Allow(g.id)
		if got := you(t, g); got.You != "types" {
			t.Errorf("lina reads %+v", got)
		}
		_ = g.Input([]byte("a"))
		o.TakeBack()
		st.during = o.TakeBack
		g.Ask()
		o.Allow(g.id)
		_ = g.Input([]byte("late"))
		if got := st.typed.String(); got != "lina=true lina:a lina=false lina=true lina=false " {
			t.Errorf("%q", got)
		}
		if got := fmt.Sprint(lina.ended); got != "[0s 1 taken_back 0s 0 taken_back]" {
			t.Error(got)
		}
	})
}

func TestTakeBackWhileAllowIsChecked(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, st, o := open(t)
		lina := &person{name: "lina", slow: 2 * time.Second}
		g := join(t, s, lina)
		g.Ask()
		go o.Allow(g.id)
		time.Sleep(time.Second)
		_ = g.Input([]byte("early"))
		o.TakeBack()
		time.Sleep(2 * time.Second)
		synctest.Wait()
		_ = g.Input([]byte("late"))
		if st.typed.Len() != 0 || fmt.Sprint(lina.ended) != "[0s 0 taken_back]" {
			t.Errorf("%q, %v", st.typed.String(), lina.ended)
		}
	})
}

func TestNotAllowed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, _, o := open(t)
		g := join(t, s, &person{name: "lina", no: errors.New("no hosts:exec")})
		g.Ask()
		o.Allow(g.id)
		if got := you(t, g); got.You != "looks" || got.Last != NoAccess {
			t.Errorf("%+v", got)
		}
		g.Ask()
		o.Refuse(g.id)
		g.Ask()
		if got := you(t, g); got.You != "looks" || got.Last != Refused || got.AskAgainMs != 30_000 {
			t.Errorf("right after a no: %+v", got)
		}
		time.Sleep(30 * time.Second)
		g.Ask()
		if got := you(t, g); got.You == "types" {
			t.Errorf("after 30 s: %+v", got)
		}
	})
}

func TestWhoIsBarredCannotAsk(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, st, o := open(t)
		g := join(t, s, &person{name: "lina", barred: true})
		g.Ask()
		o.Allow(1)
		_ = g.Input([]byte("ls"))
		if got := you(t, g); got.You != "looks" || !got.Barred || st.typed.Len() > 0 {
			t.Errorf("%+v, typed %q", got, st.typed.String())
		}
	})
}

func TestWhoGetsIn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, _, o := open(t)
		o.Share(false)
		if _, err := s.Join(&person{}, false); !errors.Is(err, ErrNotShared) {
			t.Error("not shared:", err)
		}
		admin, err := s.Join(&person{name: "zhaomin"}, true)
		if err != nil {
			t.Fatal(err)
		}
		if _, state, _ := read(o.queue); !strings.Contains(state, `"name":"zhaomin","uninvited":true`) {
			t.Error("the owner reads", state)
		}
		o.Share(true)
		guest := join(t, s, &person{})
		o.Share(false)
		if _, _, why := read(guest.queue); why != Unshared {
			t.Error("the guest left for", why)
		}
		if _, _, why := read(admin.queue); why != "" {
			t.Error("an administrator left for", why)
		}
		o.Leave()
		if _, _, why := read(admin.queue); why != Unseen {
			t.Error("without the owner's page the administrator left for", why)
		}
		if _, err := s.Join(&person{}, true); !errors.Is(err, ErrUnseen) {
			t.Error("without the owner's page:", err)
		}
		s.Attach().Share(true)
		for range maxGuests {
			join(t, s, &person{})
		}
		if _, err := s.Join(&person{}, false); !errors.Is(err, ErrFull) {
			t.Error("11 guests:", err)
		}
		s.Close()
		if _, err := s.Join(&person{}, true); !errors.Is(err, ErrNotShared) || s.hub.Get("x") != nil || s.Attach() != nil {
			t.Error("after the end:", err)
		}
	})
}

// late begins only when told to.
type late struct {
	stream
	start chan []byte
}

func (l *late) Begin(g *Guest) { g.From(); g.Start(<-l.start) }

func TestTheScreenComesBeforeWhatFollows(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, _, _ := open(t)
		l := &late{start: make(chan []byte)}
		s.Stream = l
		s.Resize(120, 30)
		s.Output([]byte("before "))
		g := join(t, s, &person{})
		s.Output([]byte("after"))
		if out, _, _ := read(g.queue); out != "" {
			t.Errorf("got %q without the screen", out)
		}
		l.start <- []byte("screen ")
		synctest.Wait()
		if out, _, _ := read(g.queue); out != "screen after" {
			t.Errorf("got %q", out)
		}
	})
}

// However often it is wanted, the screen comes once, in place in the output.
func TestRedraw(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, _, _ := open(t)
		g := join(t, s, &person{})
		read(g.queue)
		for range 5 {
			g.Redraw()
		}
		s.Output([]byte("before "))
		time.Sleep(redrawPause)
		synctest.Wait()
		s.Output([]byte(" after"))
		if out, _, _ := read(g.queue); out != "before screen after" {
			t.Errorf("got %q", out)
		}
		g.Redraw()
		time.Sleep(redrawPause)
		synctest.Wait()
		if out, _, _ := read(g.queue); out != "screen" {
			t.Errorf("the next time got %q", out)
		}
	})
}

func TestASlowGuestIsCutAndHoldsNobodyBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, _, _ := open(t)
		slow, quick := join(t, s, &person{}), join(t, s, &person{})
		part := make([]byte, 32<<10)
		for range 64 { // 2 MiB
			s.Output(part)
			if out, _, _ := read(quick.queue); !strings.HasSuffix(out, string(part)) {
				t.Fatal("the other guest misses output")
			}
		}
		if out, _, why := read(slow.queue); why != Behind || out != "" {
			t.Errorf("ended for %q with %d bytes", why, len(out))
		}
	})
}

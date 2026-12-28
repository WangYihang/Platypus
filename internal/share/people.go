package share

import (
	"context"
	"slices"
	"time"
)

// Owner is the page of who opened it: there they share it and let others type.
type Owner struct {
	*queue
	share *Share
}

// Guest is the page of somebody else.
type Guest struct {
	*queue
	share     *Share
	person    Person
	id        int
	uninvited bool

	// Under mu of the share.
	from  bool // gets the output
	draws bool // Begin runs, or will
	fell  time.Time
	falls int // behind the pictures, in a row
	asks  bool
	again time.Time // no question before that
	last  string    // what became of their right to type
}

// Attach is the owner's page, in place of an earlier one. It is nil when it is
// over.
func (s *Share) Attach() *Owner {
	o := &Owner{queue: newQueue(), share: s}
	s.change(func() func() {
		if s.closed {
			o = nil
			return nil
		}
		if s.owner != nil {
			s.owner.close(Replaced)
		}
		s.owner = o
		return nil
	})
	return o
}

// Leave: the page is gone. Nobody types or looks on uninvited meanwhile.
func (o *Owner) Leave() {
	s := o.share
	s.change(func() func() {
		if s.owner != o {
			return nil
		}
		return s.ownerAway()
	})
}

func (s *Share) ownerAway() func() {
	s.owner = nil
	s.sendAway(Unseen, func(g *Guest) bool { return g.uninvited })
	return s.endTyping(OwnerAway)
}

// NewOwner: from now on the owner is there with this sign-in, or, if it is "",
// is not there. A page that is open belongs to the one before.
func (s *Share) NewOwner(signIn string) {
	s.change(func() func() {
		s.SignIn = signIn
		if s.owner == nil {
			return nil
		}
		s.owner.close(Replaced)
		return s.ownerAway()
	})
}

// OwnedWith is whether this is the sign-in of the owner.
func (s *Share) OwnedWith(signIn string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return signIn != "" && s.SignIn == signIn
}

// Share begins to share, or stops it.
func (o *Owner) Share(on bool) {
	s := o.share
	s.change(func() func() {
		if s.owner != o || s.shared == on {
			return nil
		}
		s.shared = on
		var after func()
		if !on {
			after = s.endTyping(TakenBack)
			s.sendAway(Unshared, func(g *Guest) bool { return !g.uninvited })
		}
		return func() {
			if after != nil {
				after()
			}
			s.Toggled(on)
		}
	})
}

// Allow lets the guest type who asked for it, in place of any other.
func (o *Owner) Allow(guest int) {
	s := o.share
	var t *typing
	s.change(func() func() {
		g := s.guest(guest)
		if s.owner != o || g == nil || !g.asks {
			return nil
		}
		after := s.endTyping(Replaced)
		g.asks, g.last = false, ""
		t = &typing{guest: g}
		s.typing = t
		return after
	})
	if t == nil {
		return
	}
	may, stop, err := t.guest.person.BeginTyping()
	var late bool
	// Until the turn has begun: what the guest types once they are told waits for it.
	s.turn.Lock()
	s.change(func() func() {
		switch {
		case s.typing != t: // taken back meanwhile
			late = err == nil
		case err != nil:
			s.typing, t.guest.last = nil, NoAccess
		default:
			t.begun, t.since, t.stop = true, time.Now(), stop
		}
		return nil
	})
	if !late && err == nil {
		s.beginTurn(t)
	}
	s.turn.Unlock()
	if late {
		stop()
		t.guest.person.TypingEnded(0, 0, TakenBack)
		return
	}
	if err == nil {
		context.AfterFunc(may, func() { s.end(t, NoAccess) })
	}
}

// Refuse says no to the guest who asked.
func (o *Owner) Refuse(guest int) {
	s := o.share
	s.change(func() func() {
		if g := s.guest(guest); s.owner == o && g != nil && g.asks {
			g.asks, g.last, g.again = false, Refused, time.Now().Add(askAgainAfter)
		}
		return nil
	})
}

// TakeBack ends the right to type.
func (o *Owner) TakeBack() {
	s := o.share
	s.change(func() func() {
		if s.owner != o {
			return nil
		}
		return s.endTyping(TakenBack)
	})
}

func (s *Share) end(t *typing, why string) {
	s.change(func() func() {
		if s.typing != t {
			return nil
		}
		return s.endTyping(why)
	})
}

// Join lets p look on. Uninvited it need not be shared: the caller has checked
// that they may.
func (s *Share) Join(p Person, uninvited bool) (*Guest, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.mayJoin(uninvited); err != nil {
		return nil, err
	}
	s.lastID++
	g := &Guest{queue: newQueue(), share: s, person: p, id: s.lastID, uninvited: !s.shared, draws: true}
	s.guests = append(s.guests, g)
	g.push(text(s.About()))
	s.tell()
	if s.InPictures {
		go s.askFull(g)
	} else {
		go s.Begin(g)
	}
	return g, nil
}

// MayJoin is the error that Join would return now.
func (s *Share) MayJoin(uninvited bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mayJoin(uninvited)
}

func (s *Share) mayJoin(uninvited bool) error {
	switch {
	case s.closed, !s.shared && !uninvited:
		return ErrNotShared
	case !s.shared && s.owner == nil:
		return ErrUnseen
	case len(s.guests) >= maxGuests:
		return ErrFull
	}
	return nil
}

// Uninvited: it was not shared when g came.
func (g *Guest) Uninvited() bool { return g.uninvited }

// Leave: the page is gone.
func (g *Guest) Leave() {
	s := g.share
	s.change(func() func() {
		var after func()
		if s.typing != nil && s.typing.guest == g {
			after = s.endTyping(Stopped)
		}
		s.sendAway(Ended, func(o *Guest) bool { return o == g })
		return after
	})
}

// Ask asks the owner to let g type.
func (g *Guest) Ask() {
	g.share.change(func() func() {
		types := g.share.typing != nil && g.share.typing.guest == g
		if !types && !g.person.Barred() && !time.Now().Before(g.again) {
			g.asks, g.last = true, ""
		}
		return nil
	})
}

// Stop withdraws the question, or gives the right to type back.
func (g *Guest) Stop() {
	s := g.share
	s.change(func() func() {
		g.asks = false
		if s.typing == nil || s.typing.guest != g {
			return nil
		}
		return s.endTyping(Stopped)
	})
}

// Input is what g typed. Without the right to, it is dropped.
func (g *Guest) Input(p []byte) error {
	s := g.share
	s.mu.Lock()
	t := s.typing
	may := t != nil && t.guest == g && t.begun
	s.mu.Unlock()
	if !may {
		return nil
	}
	if _, ok := s.Stream.(Turns); ok {
		s.turn.Lock()
		defer s.turn.Unlock()
		if s.acting != t {
			return nil
		}
	}
	t.bytes.Add(int64(len(p)))
	return s.Input(g.person.Name(), p)
}

// From: g gets the output from here on, once Start gave them what was before.
func (g *Guest) From() {
	g.share.mu.Lock()
	defer g.share.mu.Unlock()
	g.push(g.share.size())
	g.hold()
	g.from = true
}

// Start gives g the screen at the point of From.
func (g *Guest) Start(screen []byte) {
	g.share.mu.Lock()
	g.draws = false
	g.share.mu.Unlock()
	g.release(Message{Data: screen})
}

// Redraw gives g the screen again: the owner's window grew, and shows lines from
// before g came.
func (g *Guest) Redraw() {
	g.share.mu.Lock()
	defer g.share.mu.Unlock()
	if g.draws || g.share.InPictures {
		return
	}
	g.draws = true
	time.AfterFunc(redrawPause, func() { g.share.Begin(g) })
}

func (s *Share) guest(id int) *Guest {
	if i := slices.IndexFunc(s.guests, func(g *Guest) bool { return g.id == id }); i >= 0 {
		return s.guests[i]
	}
	return nil
}

// ownerState and guestState are how it is now, for the pages.
type ownerState struct {
	Type   string       `json:"type"`
	Shared bool         `json:"shared"`
	Guests []guestEntry `json:"guests"`
	Typing int          `json:"typing,omitempty"` // the ID of a guest
}

type guestEntry struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	Uninvited bool   `json:"uninvited,omitempty"`
	Asks      bool   `json:"asks,omitempty"`
}

type guestState struct {
	Type       string `json:"type"`
	Typing     string `json:"typing,omitempty"` // a name
	You        string `json:"you"`              // looks, asks or types
	Last       string `json:"last,omitempty"`
	AskAgainMs int64  `json:"ask_again_ms,omitempty"`
	Barred     bool   `json:"barred,omitempty"`
}

// tell sends everybody how it is now.
func (s *Share) tell() {
	types := ""
	var typing *Guest
	if t := s.typing; t != nil && t.begun {
		typing, types = t.guest, t.guest.person.Name()
	}
	own := ownerState{Type: "state", Shared: s.shared, Guests: []guestEntry{}}
	for _, g := range s.guests {
		own.Guests = append(own.Guests, guestEntry{ID: g.id, Name: g.person.Name(), Uninvited: g.uninvited, Asks: g.asks})
		st := guestState{Type: "state", Typing: types, You: "looks", Last: g.last, AskAgainMs: max(0, time.Until(g.again).Milliseconds()), Barred: g.person.Barred()}
		switch {
		case g == typing:
			st.You, own.Typing = "types", g.id
		case g.asks:
			st.You = "asks"
		}
		g.push(text(st))
	}
	if s.owner != nil {
		s.owner.push(text(own))
	}
}

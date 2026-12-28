// Package share lets others look on at, and type into, what one person has
// open. It knows who is there, who asks and who may type, but neither terminals
// nor HTTP (docs/design/share-terminal.md).
package share

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

const (
	maxGuests = 10
	// askAgainAfter is how long a guest waits after a no.
	askAgainAfter = 30 * time.Second
	// redrawPause is how long a wish for the screen collects others like it.
	redrawPause = 300 * time.Millisecond
)

// Why a guest does not get in.
var (
	ErrNotShared = errors.New("it is not shared")
	ErrFull      = errors.New("there are 10 guests already")
	// ErrUnseen: nobody looks on uninvited unless the owner's page shows it.
	ErrUnseen = errors.New("the owner's page cannot show who looks on")
)

// Why a guest is sent away: the reason their page gets.
const (
	Ended    = "ended"    // what was shared is over
	Unshared = "unshared" // the owner stopped sharing it
	Behind   = "behind"   // the guest reads too slowly, and may come back
	Unseen   = "unseen"   // see ErrUnseen
)

// Why somebody may no longer type, or was not let: Guest state "last".
const (
	Refused   = "refused"
	TakenBack = "taken_back"
	Replaced  = "replaced" // by another guest
	NoAccess  = "no_access"
	OwnerAway = "owner_away" // nobody could take it back
	Stopped   = "stopped"    // the guest gave it back or left
)

// Stream is what is shared.
type Stream interface {
	// Begin gives a guest what they need to see what is there now, in place of
	// anything before: it calls From at one point of the output and then Start.
	Begin(g *Guest)
	// Input is what a guest typed.
	Input(name string, p []byte) error
}

// Turns is a Stream that must know who may type, before and after their Input.
type Turns interface {
	Typing(name string, may bool)
}

// Person is who a guest is.
type Person interface {
	Name() string
	// Barred: they may never type here, so they need not ask.
	Barred() bool
	// BeginTyping asks whether they may type now; the context ends when they
	// no longer may, or with stop.
	BeginTyping() (may context.Context, stop func(), err error)
	// TypingEnded follows each BeginTyping without an error.
	TypingEnded(took time.Duration, bytes int64, why string)
}

// Config is what is open, and whose it is.
type Config struct {
	ID string
	// UserID is the owner. Of a terminal only.
	UserID string
	// SignIn is that of the owner: another one is not their page. NewOwner
	// changes it.
	SignIn string
	// About gives what a guest's page is told first, as JSON.
	About func() any
	Stream
	// AgentID and Drop name it to the agent, which finds out where files belong
	// that the owner drops on it. Drop is nil if the agent cannot.
	AgentID string
	Drop    *v2pb.DropPlaceRequest
	// InPictures: it is shown with Share.Pictures, and Begin only asks for a full
	// one.
	InPictures bool
	// Answers says whether the way to it works; nil if guests are not told.
	Answers func() bool
	// End ends it, for by.
	End func(by string)
	// Toggled is told when the owner begins and stops sharing.
	Toggled func(shared bool)
}

// endingsKept is how long the hub remembers how something ended.
const endingsKept = time.Hour

// Ending is how something of a user ended, for a page of theirs that comes back.
type Ending struct {
	UserID string
	Code   int
	Reason string
	at     time.Time
}

// Hub has everything that is open on this replica, shared or not.
type Hub struct {
	mu      sync.Mutex
	open    map[string]*Share
	endings map[string]Ending
}

// NewHub returns an empty hub.
func NewHub() *Hub { return &Hub{open: map[string]*Share{}, endings: map[string]Ending{}} }

// Remember notes how what has this ID ended.
func (h *Hub) Remember(id string, e Ending) {
	h.mu.Lock()
	defer h.mu.Unlock()
	e.at = time.Now()
	maps.DeleteFunc(h.endings, func(_ string, old Ending) bool { return e.at.Sub(old.at) > endingsKept })
	h.endings[id] = e
}

// Ending is how what the user had under this ID ended, if that is known.
func (h *Hub) Ending(id, userID string) (Ending, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	e, ok := h.endings[id]
	return e, ok && e.UserID == userID
}

// Open adds something, until its Close.
func (h *Hub) Open(cfg Config) *Share {
	s := &Share{Config: cfg, hub: h}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.open[cfg.ID] = s
	return s
}

// Get returns what has this ID, or nil.
func (h *Hub) Get(id string) *Share {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.open[id]
}

// Share is something open, and who is there.
type Share struct {
	Config
	hub *Hub

	mu         sync.Mutex
	shared     bool
	closed     bool
	cols, rows uint32
	owner      *Owner // nil while their page is not there
	guests     []*Guest
	lastID     int
	typing     *typing
	points     [2]point // of the owner and of who may type
	askedFull  time.Time

	turn   sync.Mutex // taken before mu; held during the Input of Turns
	acting *typing    // whose turn it is, for Turns
}

// typing is the right of one guest to type.
type typing struct {
	guest *Guest
	begun bool // their access was checked
	since time.Time
	bytes atomic.Int64
	stop  func()
}

// Close sends everybody away: it is over.
func (s *Share) Close() {
	s.hub.mu.Lock()
	delete(s.hub.open, s.ID)
	s.hub.mu.Unlock()
	s.change(func() func() {
		s.closed = true
		after := s.endTyping(Ended)
		s.sendAway(Ended, func(*Guest) bool { return true })
		if s.owner != nil {
			s.owner.close(Ended)
		}
		return after
	})
}

// Output goes to every guest who has begun.
func (s *Share) Output(p []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.guests) == 0 {
		return
	}
	p = slices.Clone(p) // one copy for all: they read it later
	s.toBegun(Message{Data: p})
}

// Resize tells the guests the size of the owner's window.
func (s *Share) Resize(cols, rows uint32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cols, s.rows = cols, rows
	s.toBegun(s.size())
}

func (s *Share) size() Message {
	return text(map[string]any{"type": "size", "columns": s.cols, "rows": s.rows})
}

// toBegun sends m to the guests who have begun. Who is too far behind is closed
// by that, and leaves when their page notices.
func (s *Share) toBegun(m Message) {
	for _, g := range s.guests {
		if g.from {
			g.push(m)
		}
	}
}

// change does something under the lock, tells everybody how it is now, and then
// does what the change left to do without the lock.
func (s *Share) change(do func() func()) {
	s.mu.Lock()
	after := do()
	s.tell()
	s.mu.Unlock()
	if after != nil {
		after()
	}
}

// endTyping takes the right to type from who has it. What it returns writes that
// down, without the lock.
func (s *Share) endTyping(why string) func() {
	t := s.typing
	if t == nil {
		return nil
	}
	s.typing = nil
	t.guest.last = why
	if !t.begun {
		return nil // Allow sees that it is over
	}
	return func() {
		t.stop()
		s.endTurn(t)
		t.guest.person.TypingEnded(time.Since(t.since), t.bytes.Load(), why)
	}
}

// beginTurn tells the stream who types from now on, unless that is over already.
// The caller holds s.turn.
func (s *Share) beginTurn(t *typing) {
	turns, ok := s.Stream.(Turns)
	if !ok {
		return
	}
	s.mu.Lock()
	now := s.typing
	s.mu.Unlock()
	if now != t {
		return
	}
	if s.acting != nil {
		turns.Typing(s.acting.guest.person.Name(), false)
	}
	s.acting = t
	turns.Typing(t.guest.person.Name(), true)
}

// endTurn tells it that nothing more of t comes.
func (s *Share) endTurn(t *typing) {
	turns, ok := s.Stream.(Turns)
	if !ok {
		return
	}
	s.turn.Lock()
	defer s.turn.Unlock()
	if s.acting == t {
		s.acting = nil
		turns.Typing(t.guest.person.Name(), false)
	}
}

func (s *Share) sendAway(why string, who func(*Guest) bool) {
	s.guests = slices.DeleteFunc(s.guests, func(g *Guest) bool {
		if who(g) {
			g.close(why)
			return true
		}
		return false
	})
}

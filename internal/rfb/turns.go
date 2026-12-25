package rfb

import (
	"slices"
	"sync"
	"time"
)

// ownerRests is how long the owner of a desktop does nothing before a guest goes
// on. As long after what the guest did, the owner's mouse moves nothing.
const ownerRests = 2 * time.Second

// Turns lets two people use the keyboard and the mouse of a desktop, which has
// one of each: one at a time, and the owner comes first
// (docs/design/share-terminal.md).
type Turns struct {
	mu           sync.Mutex
	owner, guest Hands
	ownerActed   time.Time
	guestActed   time.Time
	guestMay     bool
	letGo        func([]byte) error // sends one message of the guest
}

// Hands are the keys and buttons that somebody holds, each with the message that
// lets go of it.
type Hands struct {
	keys    []heldKey
	buttons []byte
}

type heldKey struct {
	id    uint64
	letGo []byte
}

// Key notes a key that went down, or up if letGo is nil.
func (h *Hands) Key(id uint64, letGo []byte) {
	h.keys = slices.DeleteFunc(h.keys, func(k heldKey) bool { return k.id == id })
	if letGo != nil {
		h.keys = append(h.keys, heldKey{id, letGo})
	}
}

// Buttons notes what lets go of all buttons that are down now, or nil.
func (h *Hands) Buttons(letGo []byte) { h.buttons = letGo }

func (h *Hands) hold() bool { return len(h.keys) > 0 || h.buttons != nil }

// Act is one message with input.
type Act struct {
	// Moves: it only moves the mouse.
	Moves bool
	// Note tells what is held after it.
	Note func(*Hands)
	// Send records the message and sends it.
	Send func() error
}

// Owner passes on what the owner does. A key or a click takes over from the guest.
func (t *Turns) Owner(a Act) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := time.Now()
	if a.Moves && t.owner.buttons == nil {
		if t.guestMay && now.Sub(t.guestActed) < ownerRests {
			return nil
		}
	} else {
		t.ownerActed = now
		if err := t.freeGuest(); err != nil {
			return err
		}
	}
	if err := a.Send(); err != nil {
		return err
	}
	a.Note(&t.owner)
	return nil
}

// Guest passes on what a guest does, or drops it while it is the owner's turn.
func (t *Turns) Guest(a Act) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := time.Now()
	if !t.guestMay || t.owner.hold() || now.Sub(t.ownerActed) < ownerRests {
		return nil
	}
	t.guestActed = now
	if err := a.Send(); err != nil {
		return err
	}
	a.Note(&t.guest)
	return nil
}

// Let says whether a guest may act from now on. What an earlier one holds is let
// go. letGo sends one message for the new one, who begins with begin.
func (t *Turns) Let(may bool, letGo func([]byte) error, begin func()) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	err := t.freeGuest()
	t.guestMay, t.guestActed, t.letGo = may, time.Time{}, letGo
	if begin != nil {
		begin()
	}
	return err
}

func (t *Turns) freeGuest() error {
	held := t.guest
	t.guest = Hands{}
	for _, k := range slices.Backward(held.keys) {
		if err := t.letGo(k.letGo); err != nil {
			return err
		}
	}
	if held.buttons == nil {
		return nil
	}
	return t.letGo(held.buttons)
}

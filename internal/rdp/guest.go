package rdp

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"io"

	"github.com/WangYihang/Platypus/internal/rfb"
)

// AskFull has the next picture for the recorder be a full one.
func (s *Session) AskFull() error {
	if s.updates.screen != nil {
		s.updates.screen.ask()
	}
	return nil
}

// LetGuest says whether a guest may use the keyboard and the mouse, which is
// recorded with r.
func (s *Session) LetGuest(may bool, r rfb.Input) error {
	return s.turns.Let(may, func(raw []byte) error {
		f, err := readFrame(bufio.NewReader(bytes.NewReader(raw)), browserSide)
		if err != nil {
			return err
		}
		events, err := readInput(f)
		if err != nil {
			return err
		}
		return s.act(raw, events, &s.guest).Send()
	}, func() {
		s.guest = hands{r: r, keys: keyboard{numLock: s.owner.keys.numLock, capsLock: s.owner.keys.capsLock}}
	})
}

// Guest passes on the input in messages of a guest. Another message ends their
// page.
func (s *Session) Guest(p []byte) error {
	in := bufio.NewReader(bytes.NewReader(p))
	for messages := 1; ; messages++ {
		f, err := readFrame(in, browserSide)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if !f.fast {
			return broken("a guest sent something else than input")
		}
		events, err := readInput(f)
		if err != nil {
			return err
		}
		if messages > rfb.GuestAtOnce {
			return rfb.ErrManyAtOnce
		}
		if err := s.browser.Takes(); err != nil {
			return err
		}
		waitForKeys(s.guestTypes, events)
		if err := s.turns.Guest(s.act(f.raw, events, &s.guest)); err != nil {
			return err
		}
	}
}

// act is the message raw with these events, by h.
func (s *Session) act(raw []byte, events []event, h *hands) rfb.Act {
	moves := true
	for _, e := range events {
		moves = moves && e.moves()
	}
	return rfb.Act{
		Moves: moves,
		Send: func() error {
			for _, e := range events {
				h.do(e)
			}
			return s.send(raw)
		},
		Note: func(held *rfb.Hands) {
			for _, e := range events {
				note(held, e, h.mouse)
			}
		},
	}
}

// note tells what is held after an event, with the mouse as it is then.
func note(held *rfb.Hands, e event, m mouse) {
	switch e.kind {
	case eventKey, eventCharacter:
		id := uint64(e.kind)<<32 | uint64(e.a)<<8 | uint64(e.flags&^keyReleased) //nolint:gosec // G115: not negative
		if e.flags&keyReleased != 0 {
			held.Key(id, nil)
			return
		}
		up := []byte{byte(e.kind<<5 | e.flags | keyReleased), byte(e.a)} //nolint:gosec // G115: 8 bits
		if e.kind == eventCharacter {
			up = append(up, byte(e.a>>8)) //nolint:gosec // G115: 16 bits
		}
		held.Key(id, fastMessage(1, up))
	case eventMouse, eventMouseMore:
		held.Buttons(m.letGo())
	}
}

// letGo is the message that lets go of all buttons that are down, or nil.
func (m mouse) letGo() []byte {
	var events []byte
	count := 0
	for kind, buttons := range map[int][][2]int{eventMouse: mainButtons, eventMouseMore: sideButtons} {
		for _, b := range buttons {
			if m.buttons&b[1] == 0 {
				continue
			}
			count++
			events = append(events, byte(kind<<5)) //nolint:gosec // G115: 3 bits
			for _, n := range []int{b[0], m.x, m.y} {
				events = binary.LittleEndian.AppendUint16(events, uint16(n)) //nolint:gosec // G115: from 16 bits
			}
		}
	}
	if count == 0 {
		return nil
	}
	return fastMessage(count, events)
}

// fastMessage is a message of input with a few events.
func fastMessage(count int, events []byte) []byte {
	return append([]byte{byte(count << 2), byte(2 + len(events))}, events...) //nolint:gosec // G115: at most 5 events
}

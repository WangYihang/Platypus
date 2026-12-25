package rfb

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"time"
)

// Input is what a recorder keeps of what somebody does.
type Input interface {
	// Key has the scancode too if the browser sent one, else 0: a desktop may go
	// by it, whatever the keysym says.
	Key(down bool, keysym, scancode uint32, text string)
	Pointer(x, y, buttons int)
	Paste(text []byte)
}

// AskFull asks the desktop for a full picture, for a guest who has none.
func (s *Session) AskFull() error {
	size := s.watch.size.Load()
	if size == nil {
		return nil
	}
	return s.send(fullRequest(*size))
}

// LetGuest says whether a guest may use the keyboard and the mouse, which is
// recorded with r.
func (s *Session) LetGuest(may bool, r Input) error {
	return s.turns.Let(may, func(msg []byte) error {
		recordInput(s.guest, msg)
		return s.send(msg)
	}, func() { s.guest = r })
}

// Guest passes on the input in messages of a guest, and leaves out the others.
func (s *Session) Guest(p []byte) error {
	in := bufio.NewReader(bytes.NewReader(p))
	for messages := 1; ; messages++ {
		msg, err := readBrowserMessage(in)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if msg, err = s.ofGuest(msg); err != nil {
			return err
		}
		if msg == nil {
			continue
		}
		if messages > GuestAtOnce {
			return ErrManyAtOnce
		}
		if err := s.guestDoes(msg); err != nil {
			return err
		}
	}
}

func (s *Session) guestDoes(msg []byte) error {
	if err := s.browser.Takes(); err != nil {
		return err
	}
	if isKey(msg) {
		s.guestTypes.Wait()
	}
	return s.turns.Guest(s.act(msg, func() Input { return s.guest }, s.sendGuests))
}

// ofGuest is what of msg a guest may send, or nil.
func (s *Session) ofGuest(msg []byte) ([]byte, error) {
	if !isInput(msg[0]) {
		return nil, nil
	}
	msg, err := s.checkBrowser(msg)
	if err != nil || msg != nil && msg[0] == msgCutText && !s.guestMayCut(msg) {
		return nil, err
	}
	return msg, nil
}

func carriesText(msg []byte) bool {
	_, ok := pasted(msg)
	return ok
}

// act is msg, which has input.
func (s *Session) act(msg []byte, by func() Input, send func([]byte) error) Act {
	return Act{
		Moves: msg[0] == msgPointer && buttonsOf(msg) == 0,
		Note:  func(h *Hands) { note(h, msg) },
		Send: func() error {
			s.watch.input.Store(time.Now().UnixNano())
			recordInput(by(), msg)
			return send(msg)
		},
	}
}

func note(h *Hands, msg []byte) {
	switch msg[0] {
	case msgKey, msgQEMU:
		up := bytes.Clone(msg)
		down := msg[1] != 0
		id := uint64(binary.BigEndian.Uint32(msg[4:]))
		up[1] = 0
		if msg[0] == msgQEMU {
			down = msg[2]|msg[3] != 0
			id = 1<<32 | uint64(binary.BigEndian.Uint32(msg[8:]))
			up[2], up[3] = 0, 0
		}
		if !down {
			up = nil
		}
		h.Key(id, up)
	case msgPointer:
		if buttonsOf(msg) == 0 {
			h.Buttons(nil)
			return
		}
		up := bytes.Clone(msg)
		up[1] &= extendedPointer
		clear(up[6:])
		h.Buttons(up)
	}
}

func buttonsOf(msg []byte) int {
	buttons := int(msg[1] &^ extendedPointer)
	if len(msg) > 6 {
		buttons |= int(msg[6]) << 7
	}
	return buttons
}

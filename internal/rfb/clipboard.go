package rfb

import (
	"encoding/binary"
	"slices"
)

// The extended form of a text for the clipboard, which carries all characters:
// one side announces a text, and the other asks for it when somebody pastes.
const (
	cutCaps    = 1 << 24 // what a side knows of this form
	cutRequest = 1 << 25
	cutNotify  = 1 << 27
	cutProvide = 1 << 28 // it has the content
	cutText    = 1
	cutFormats = 1<<16 - 1
)

// announceText says that there is a text.
var announceText = []byte{msgCutText, 0, 0, 0, 0xff, 0xff, 0xff, 0xfc, cutNotify >> 24, 0, 0, cutText}

// cutFlags are those of the extended form, and 0 for a message of the other form.
func cutFlags(msg []byte) uint32 {
	if len(msg) < 12 || int32(binary.BigEndian.Uint32(msg[4:])) >= 0 { //nolint:gosec // G115: signed by the protocol
		return 0
	}
	return binary.BigEndian.Uint32(msg[8:])
}

// Unicode says whether the desktop takes more than Latin characters.
func (s *Session) Unicode() bool { return s.unicode.Load() }

// desktopCut looks at the message for the clipboard that comes next, and says
// whether the browser must not see it. The owner's browser would answer with its
// own text when the desktop asks for the one of a guest.
func (s *Session) desktopCut(d *desktopReader) (hide bool) {
	if !s.clipboard.Load() {
		return true
	}
	if d.to.Flush() != nil {
		return false // the next write says it
	}
	head, _ := d.from.Peek(8) // whoever reads the message finds the error
	if len(head) == 8 && head[4] >= 0x80 && cutTextSize(head[4:]) >= 4 {
		head, _ = d.from.Peek(12)
	}
	flags := cutFlags(head)
	switch {
	case flags&cutCaps != 0:
		const needs = cutNotify | cutProvide | cutText
		s.unicode.Store(flags&needs == needs)
	case flags&cutRequest != 0:
		return s.provideGuests()
	}
	return false
}

// provideGuests sends the text of a guest if that is the last one announced. It
// does not wait: the desktop may read only after it was read.
func (s *Session) provideGuests() bool {
	msg := s.guestCut.Load()
	if msg == nil {
		return false
	}
	if s.providing.CompareAndSwap(false, true) {
		go func() {
			defer s.providing.Store(false)
			_ = s.send(*msg) // Run ends with the connection
		}()
	}
	return true
}

// sendGuests sends a message of a guest, or announces the text in it.
func (s *Session) sendGuests(msg []byte) error {
	if msg[0] != msgCutText || cutFlags(msg) == 0 {
		return s.send(msg)
	}
	msg = slices.Clone(msg)
	s.guestCut.Store(&msg)
	return s.send(announceText)
}

// guestMayCut: a guest sends a text, in a form that the desktop knows.
func (s *Session) guestMayCut(msg []byte) bool {
	if int32(binary.BigEndian.Uint32(msg[4:])) >= 0 { //nolint:gosec // G115: signed by the protocol
		return true
	}
	if !s.Unicode() || cutFlags(msg) != cutProvide|cutText {
		return false
	}
	_, err := unpackText(msg[12:])
	return err == nil
}

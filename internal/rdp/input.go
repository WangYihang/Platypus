package rdp

// Events of the input ([MS-RDPBCGR] 2.2.8.1.2.2).
const (
	eventKey         = 0
	eventMouse       = 1
	eventMouseMore   = 2 // the buttons at the side
	eventLocks       = 3
	eventCharacter   = 4
	eventTime        = 6
	keyReleased      = 1
	keyExtended      = 2
	keyExtendedMore  = 4
	lockNum          = 2
	lockCaps         = 4
	mouseDown        = 0x8000
	mouseWheel       = 0x0200
	mouseWheelAcross = 0x0400
	mouseNegative    = 0x0100
	mouseOthers      = 0xf800 // a move, and buttons
)

// The buttons as in recordings: those of RFB.
const (
	buttonLeft = 1 << iota
	buttonMiddle
	buttonRight
	wheelUp
	wheelDown
	wheelLeft
	wheelRight
	buttonBack
	buttonForward
)

// maxEvents bounds those of one message, which goes to the desktop as a whole:
// many keys at once would be too fast for it.
const maxEvents = 15

// mouse is where the pointer is and which buttons are down.
type mouse struct{ x, y, buttons int }

// input reads all events of a message. One that it does not know ends the
// session: it would be missing in the recording.
func (s *Session) input(f frame) error {
	r := reader{p: f.body}
	events := int(f.raw[0] >> 2 & 0x0f)
	if events == 0 {
		events = r.u8()
	}
	if events > maxEvents {
		return broken("the browser sent %d events in one message, more than %d", events, maxEvents)
	}
	for range events {
		head := r.u8()
		if !s.event(head>>5, head&0x1f, &r) {
			return broken("the browser sent input of an unknown kind (%d)", head>>5)
		}
	}
	if r.short || len(r.p) > 0 {
		return broken("the browser sent input whose length is wrong")
	}
	return nil
}

func (s *Session) event(kind, flags int, r *reader) bool {
	switch kind {
	case eventKey:
		s.key(s.keys.code(r.u8(), flags), flags)
	case eventCharacter:
		s.key(s.keys.character(r.u16()), flags)
	case eventMouse:
		return s.pointer(r.u16(), r.u16(), r.u16())
	case eventMouseMore:
		s.sideButtons(r.u16(), r.u16(), r.u16())
	case eventLocks:
		s.keys.numLock, s.keys.capsLock = flags&lockNum != 0, flags&lockCaps != 0
	case eventTime:
		r.take(4)
	default:
		return false
	}
	return true
}

func (s *Session) key(k key, flags int) {
	s.typing.Wait()
	if s.recorder != nil {
		s.recorder.Key(flags&keyReleased == 0, k.sym, k.scancode, k.text)
	}
}

// pointer is false for a turn of the wheel with something else, as the recording
// would have only one of them.
func (s *Session) pointer(flags, x, y int) bool {
	if flags&(mouseWheel|mouseWheelAcross) != 0 { // which has no place of its own
		if flags&mouseOthers != 0 {
			return false
		}
		turn := wheelUp
		switch {
		case flags&mouseWheelAcross != 0 && flags&mouseNegative != 0:
			turn = wheelLeft
		case flags&mouseWheelAcross != 0:
			turn = wheelRight
		case flags&mouseNegative != 0:
			turn = wheelDown
		}
		s.recordPointer(turn)
		s.recordPointer(0)
		return true
	}
	s.mouse.x, s.mouse.y = x, y
	s.press(flags, [][2]int{{0x1000, buttonLeft}, {0x2000, buttonRight}, {0x4000, buttonMiddle}})
	return true
}

func (s *Session) sideButtons(flags, x, y int) {
	s.mouse.x, s.mouse.y = x, y
	s.press(flags, [][2]int{{1, buttonBack}, {2, buttonForward}})
}

func (s *Session) press(flags int, buttons [][2]int) {
	for _, b := range buttons {
		if flags&b[0] == 0 {
			continue
		}
		s.mouse.buttons &^= b[1]
		if flags&mouseDown != 0 {
			s.mouse.buttons |= b[1]
		}
	}
	s.recordPointer(0)
}

func (s *Session) recordPointer(turn int) {
	if s.recorder != nil {
		s.recorder.Pointer(s.mouse.x, s.mouse.y, s.mouse.buttons|turn)
	}
}

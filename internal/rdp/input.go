package rdp

import "github.com/WangYihang/Platypus/internal/rfb"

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

// hands turn the input of one person into that of a recording. r may be nil.
type hands struct {
	r     rfb.Input
	keys  keyboard
	mouse mouse
}

// event is one of the input, with its numbers.
type event struct {
	kind, flags int
	a, x, y     int // a is the key or the character, or the flags of the mouse
}

// readInput reads all events of a message. One that it does not know ends the
// session: it would be missing in the recording.
func readInput(f frame) ([]event, error) {
	r := reader{p: f.body}
	count := int(f.raw[0] >> 2 & 0x0f)
	if count == 0 {
		count = r.u8()
	}
	if count > maxEvents {
		return nil, broken("the browser sent %d events in one message, more than %d", count, maxEvents)
	}
	events := make([]event, 0, count)
	for range count {
		head := r.u8()
		e := event{kind: head >> 5, flags: head & 0x1f}
		if !e.read(&r) {
			return nil, broken("the browser sent input of an unknown kind (%d)", e.kind)
		}
		events = append(events, e)
	}
	if r.short || len(r.p) > 0 {
		return nil, broken("the browser sent input whose length is wrong")
	}
	return events, nil
}

// read is false for an unknown one, and for a turn of the wheel with something
// else, as the recording would have only one of them.
func (e *event) read(r *reader) bool {
	switch e.kind {
	case eventKey:
		e.a = r.u8()
	case eventCharacter:
		e.a = r.u16()
	case eventMouse, eventMouseMore:
		e.a, e.x, e.y = r.u16(), r.u16(), r.u16()
		return e.kind == eventMouseMore || !e.wheel() || e.a&mouseOthers == 0
	case eventLocks:
	case eventTime:
		r.take(4)
	default:
		return false
	}
	return true
}

func (e *event) wheel() bool { return e.kind == eventMouse && e.a&(mouseWheel|mouseWheelAcross) != 0 }

// moves: it only moves the mouse, or says the time.
func (e *event) moves() bool {
	return e.kind == eventTime || e.kind == eventMouse && !e.wheel() && e.a&0x7000 == 0
}

// do follows an event, and records it.
func (h *hands) do(e event) {
	switch e.kind {
	case eventKey:
		h.key(h.keys.code(e.a, e.flags), e.flags)
	case eventCharacter:
		h.key(h.keys.character(e.a), e.flags)
	case eventMouse:
		if e.wheel() {
			h.turn(e.a)
			return
		}
		h.mouse.x, h.mouse.y = e.x, e.y
		h.press(e.a, mainButtons)
	case eventMouseMore:
		h.mouse.x, h.mouse.y = e.x, e.y
		h.press(e.a, sideButtons)
	case eventLocks:
		h.keys.numLock, h.keys.capsLock = e.flags&lockNum != 0, e.flags&lockCaps != 0
	}
}

func (h *hands) key(k key, flags int) {
	if h.r != nil {
		h.r.Key(flags&keyReleased == 0, k.sym, k.scancode, k.text)
	}
}

// turn is one of the wheel, which has no place of its own.
func (h *hands) turn(flags int) {
	turn := wheelUp
	switch {
	case flags&mouseWheelAcross != 0 && flags&mouseNegative != 0:
		turn = wheelLeft
	case flags&mouseWheelAcross != 0:
		turn = wheelRight
	case flags&mouseNegative != 0:
		turn = wheelDown
	}
	h.recordPointer(turn)
	h.recordPointer(0)
}

// The buttons by their flags in the two events of the mouse.
var (
	mainButtons = [][2]int{{0x1000, buttonLeft}, {0x2000, buttonRight}, {0x4000, buttonMiddle}}
	sideButtons = [][2]int{{1, buttonBack}, {2, buttonForward}}
)

func (h *hands) press(flags int, buttons [][2]int) {
	for _, b := range buttons {
		if flags&b[0] == 0 {
			continue
		}
		h.mouse.buttons &^= b[1]
		if flags&mouseDown != 0 {
			h.mouse.buttons |= b[1]
		}
	}
	h.recordPointer(0)
}

func (h *hands) recordPointer(turn int) {
	if h.r != nil {
		h.r.Pointer(h.mouse.x, h.mouse.y, h.mouse.buttons|turn)
	}
}

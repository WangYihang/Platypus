package rfb

import (
	"bufio"
	"encoding/binary"
	"io"
)

// Messages of the browser.
const (
	msgPixelFormat  = 0
	msgEncodings    = 2
	msgRequest      = 3
	msgKey          = 4
	msgPointer      = 5
	msgCutText      = 6
	msgContinuous   = 150
	msgFence        = 248
	msgSetSize      = 251
	msgQEMU         = 255
	extendedPointer = 0x80
)

// fromBrowser passes the browser's messages on, one by one.
func (s *Session) fromBrowser(r *bufio.Reader) error {
	for {
		msg, err := readBrowserMessage(r)
		if err != nil {
			return err
		}
		if msg, err = s.checkBrowser(msg); err != nil {
			return err
		}
		if msg == nil {
			continue
		}
		if err := s.ownerDoes(msg); err != nil {
			return err
		}
	}
}

// ownerDoes passes a message on once the recording and the keys before it have room.
func (s *Session) ownerDoes(msg []byte) error {
	if s.recorder != nil && isInput(msg[0]) {
		if err := s.browser.Takes(); err != nil {
			return err
		}
	}
	if isKey(msg) {
		s.ownerTypes.Wait()
	}
	return s.passOwner(msg)
}

func isKey(msg []byte) bool { return msg[0] == msgKey || msg[0] == msgQEMU }

// passOwner sends a message, and records its input. What noVNC says about the
// clipboard by itself is nothing that its user does.
func (s *Session) passOwner(msg []byte) error {
	if msg[0] == msgCutText && cutFlags(msg)&cutNotify != 0 {
		s.guestCut.Store(nil)
	}
	if !isInput(msg[0]) || msg[0] == msgCutText && !carriesText(msg) {
		return s.send(msg)
	}
	return s.turns.Owner(s.act(msg, func() Input { return s.recorder }, s.send))
}

// readBrowserMessage reads one whole message.
func readBrowserMessage(r *bufio.Reader) ([]byte, error) {
	kind, err := r.ReadByte()
	if err != nil {
		return nil, err
	}
	head, ok := map[byte]int{
		msgPixelFormat: 20, msgEncodings: 4, msgRequest: 10, msgKey: 8, msgPointer: 6, msgCutText: 8,
		msgContinuous: 10, msgFence: 9, msgSetSize: 8, msgQEMU: 12,
	}[kind]
	if !ok {
		return nil, broken("the browser sent a message of an unknown kind, %d", kind)
	}
	msg := make([]byte, head)
	msg[0] = kind
	if _, err := io.ReadFull(r, msg[1:]); err != nil {
		return nil, err
	}
	more, err := restOf(msg)
	if err != nil {
		return nil, err
	}
	msg = append(msg, make([]byte, more)...)
	_, err = io.ReadFull(r, msg[head:])
	return msg, err
}

// restOf is how much follows the head of a message.
func restOf(head []byte) (n int, err error) {
	limit := 0
	switch head[0] {
	case msgEncodings:
		n, limit = 4*int(binary.BigEndian.Uint16(head[2:])), 4*maxEncodings
	case msgPointer:
		if head[1]&extendedPointer != 0 {
			n, limit = 1, 1
		}
	case msgCutText:
		n, limit = cutTextSize(head[4:]), MaxClipboard
	case msgFence:
		n, limit = int(head[8]), maxFence
	case msgSetSize:
		n, limit = 16*int(head[6]), 16*maxScreens
	}
	if n > limit {
		return 0, broken("the browser sent a message that is too long")
	}
	return n, nil
}

// cutTextSize reads the length of a text for the clipboard, which is negative
// for the extended form.
func cutTextSize(p []byte) int {
	n := int(int32(binary.BigEndian.Uint32(p))) //nolint:gosec // G115: signed by the protocol
	return max(n, -n)
}

// checkBrowser returns what of msg goes to the desktop, or nil.
func (s *Session) checkBrowser(msg []byte) ([]byte, error) {
	switch msg[0] {
	case msgPixelFormat:
		if [16]byte(msg[4:]) != pixelFormat {
			return nil, broken("the browser asked for other pixels than it may")
		}
	case msgRequest, msgContinuous:
		s.widen(msg)
	case msgEncodings:
		return s.keepOffered(msg), nil
	case msgPointer:
		if msg[1]&extendedPointer != 0 && !s.extendedMouse.Load() {
			return nil, broken("the browser sent mouse buttons that the desktop does not know")
		}
	case msgCutText:
		if !s.clipboard.Load() {
			return nil, nil
		}
		if providesMore(msg) {
			return nil, broken("the browser sent something else than text for the clipboard")
		}
	case msgQEMU:
		if msg[1] != 0 || !s.qemuKeys.Load() {
			return nil, broken("the browser sent keys that the desktop does not know")
		}
	}
	return msg, nil
}

// keepOffered takes out of a list of encodings what is not read here.
func (s *Session) keepOffered(msg []byte) []byte {
	out := append([]byte{}, msg[:4]...)
	for at := 4; at < len(msg); at += 4 {
		if offered(int32(binary.BigEndian.Uint32(msg[at:])), s.clipboard.Load()) { //nolint:gosec // G115: signed by the protocol
			out = append(out, msg[at:at+4]...)
		}
	}
	binary.BigEndian.PutUint16(out[2:], uint16((len(out)-4)/4)) //nolint:gosec // G115: at most maxEncodings
	return out
}

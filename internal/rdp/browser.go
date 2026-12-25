package rdp

import (
	"encoding/binary"

	"github.com/WangYihang/Platypus/internal/rfb"
)

const browserSide = "the browser"

// Kinds of data that a browser may send, beside the input on the fast path. Not
// 0x23, which stops the pictures, and with them those of the recording.
const (
	dataControl      = 0x14
	dataSynchronize  = 0x1f
	dataRefresh      = 0x21
	dataShutdown     = 0x24
	dataFonts        = 0x27
	dataBitmapCaches = 0x2b
)

// Messages of the sign-in, which begin with these flags.
const (
	signInInfo    = 0x0040
	signInLicense = 0x0080
)

// browserCheck knows how far the browser is.
type browserCheck struct {
	confirmed bool // it said what it can, after which input counts
}

// fromBrowser passes the browser's messages on, after the recording has read them.
func (s *Session) fromBrowser() error {
	var check browserCheck
	for {
		f, err := readFrame(s.fromB, browserSide)
		if err != nil {
			return err
		}
		if f.fast {
			err = s.fastInput(f)
		} else if err = check.message(f.body); err == nil {
			err = s.send(f.raw)
		}
		if err != nil {
			return err
		}
	}
}

func (s *Session) fastInput(f frame) error {
	if s.recorder != nil {
		if err := s.browser.Takes(); err != nil {
			return err
		}
	}
	events, err := readInput(f)
	if err != nil {
		return err
	}
	waitForKeys(s.ownerTypes, events)
	return s.turns.Owner(s.act(f.raw, events, &s.owner))
}

func waitForKeys(t rfb.Typing, events []event) {
	for _, e := range events {
		if e.kind == eventKey || e.kind == eventCharacter {
			t.Wait()
		}
	}
}

func (s *Session) send(raw []byte) error {
	s.sending.Lock()
	defer s.sending.Unlock()
	_, err := s.inside.Write(raw)
	return err
}

func (c *browserCheck) message(body []byte) error {
	switch mcsKind(body) {
	case mcsErect, mcsAttach, mcsJoin, mcsDisconnect:
		return nil
	case mcsFromBrowser:
		data, err := channelData(body, browserSide)
		if err != nil {
			return err
		}
		return control(data, c.control)
	}
	return broken("the browser sent a message of an unknown kind (%#x)", body[0])
}

func (c *browserCheck) control(kind int, body []byte) error {
	switch kind {
	case -1:
		// Later a desktop may take one with these flags for data.
		if !c.confirmed {
			return checkSignIn(body)
		}
	case controlConfirm:
		c.confirmed = true
		return nil
	case controlData:
		return checkData(body)
	}
	return broken("the browser sent a message of an unknown kind")
}

func checkSignIn(body []byte) error {
	switch flags := binary.LittleEndian.Uint32(body); flags {
	case signInInfo:
		return checkInfo(body[4:])
	case signInLicense:
		return nil
	default:
		return broken("the browser sent a message of an unknown kind (%#x)", flags)
	}
}

func checkData(body []byte) error {
	d, err := parseSharedData(body)
	if err != nil {
		return err
	}
	if d.packed == 0 {
		switch d.kind {
		case dataControl, dataSynchronize, dataRefresh, dataShutdown, dataFonts, dataBitmapCaches:
			return nil
		}
	}
	return broken("the browser sent data of an unknown kind (%#x)", d.kind)
}

// checkInfo reads the message after NLA that could carry the password again, now
// readable here. The browser leaves it out, and one that does not is stopped. Nor
// may it start a program, which nobody would see in the recorded input.
func checkInfo(p []byte) error {
	r := reader{p: p}
	r.take(12) // the code page, flags, the lengths of domain and user
	password, program := r.u16(), r.u16()
	switch {
	case r.short:
		return broken("the browser sent a message that is cut off")
	case password != 0:
		return broken("the browser sent the password in a way that this server could read it, so it was not passed on")
	case program != 0:
		return broken("the browser asked for a program to start")
	}
	return nil
}

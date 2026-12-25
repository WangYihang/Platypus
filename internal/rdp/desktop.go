package rdp

import (
	"bufio"

	"github.com/WangYihang/Platypus/internal/rfb"
)

const desktopSide = "the desktop"

// Kinds of data of the desktop that are read here.
const (
	dataUpdate = 0x02
	dataEnd    = 0x2f // why it will end
)

const capabilityBitmap = 2

// fromDesktop passes the desktop's messages on, after the recording has read them.
func (s *Session) fromDesktop() error {
	out := bufio.NewWriterSize(s.browser, 64<<10)
	for {
		f, err := readFrame(s.fromD, desktopSide)
		if err != nil {
			return err
		}
		if err := s.updates.pace.spend(len(f.raw)); err != nil {
			return err
		}
		if err := s.checkDesktop(f); err != nil {
			return err
		}
		if _, err := out.Write(f.raw); err != nil {
			return err
		}
		if s.fromD.Buffered() == 0 {
			if err := out.Flush(); err != nil {
				return err
			}
		}
	}
}

func (s *Session) checkDesktop(f frame) error {
	if f.fast {
		if s.recorder == nil {
			return nil
		}
		return s.updates.fast(f.body)
	}
	switch mcsKind(f.body) {
	case mcsConnect, mcsAttached, mcsJoined:
		return nil
	case mcsDisconnect:
		return &End{}
	case mcsFromDesktop:
		data, err := channelData(f.body, desktopSide)
		if err != nil {
			return err
		}
		return control(data, s.desktopControl)
	}
	return broken("the desktop sent a message of an unknown kind (%#x)", f.body[0])
}

func (s *Session) desktopControl(kind int, body []byte) error {
	switch kind {
	case -1, controlDeactivate:
		return nil
	case controlDemand:
		return s.demand(body)
	case controlData:
		return s.desktopData(body)
	case controlRedirection:
		return broken("the desktop wants to send you to another host, which is not supported")
	}
	return broken("the desktop sent a message of an unknown kind (%d)", kind)
}

func (s *Session) desktopData(body []byte) error {
	d, err := parseSharedData(body)
	if err != nil {
		return err
	}
	// Without a recording nothing is unpacked, as that takes every message.
	if s.recorder != nil {
		if d.data, err = s.updates.unpack(d.data, d.packed); err != nil {
			return err
		}
		if err := s.updates.pace.spend(len(d.data)); err != nil {
			return err
		}
	} else if d.packed&packPacked != 0 {
		return nil
	}
	switch {
	case d.kind == dataEnd:
		return readEnd(d.data)
	case s.recorder == nil || d.kind != dataUpdate:
		return nil
	}
	r := reader{p: d.data}
	if kind := r.u16(); kind <= updateSync {
		return s.updates.update(kind, d.data)
	}
	return errRuns
}

// demand reads the size of the screen out of what the desktop can.
func (s *Session) demand(body []byte) error {
	r := reader{p: body}
	r.take(4)
	name := r.u16()
	r.u16()
	r.take(name)
	count := r.u16()
	r.u16()
	for range count {
		kind, size := r.u16(), r.u16()
		set := reader{p: r.take(size - 4)}
		if r.short {
			break
		}
		if kind != capabilityBitmap {
			continue
		}
		set.take(8)
		screen := rfb.Screen{Width: set.u16(), Height: set.u16()}
		if s.recorder == nil {
			return screen.Check()
		}
		if err := s.updates.screen.resize(screen); err != nil {
			return err
		}
		return s.updates.pace.spend(screen.Width * screen.Height)
	}
	return broken("the desktop did not say how large it is")
}

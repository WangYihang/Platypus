package zmodem

import (
	"bytes"
	"context"
	"errors"
	"io"
)

// Sink takes the bytes of one file from sz. Close ends it, with nil when
// the file is complete.
type Sink interface {
	io.Writer
	Close(err error) error
}

// maxInits is how many ZSINIT are answered: sz sends one, and repeats it
// when the answer is late.
const maxInits = 5

// goodbyeText is more than sz sends after its ZFIN.
const goodbyeText = 16

// Receive takes the files sz sends. rest is the output after the start
// header. open is asked for each file; it may take its time, and return
// ErrSkip to pass over the file. Receive returns the output to show next.
func Receive(ctx context.Context, link Link, rest []byte, open func(context.Context, File) (Sink, error)) ([]byte, error) {
	return run(ctx, link, rest, func(s *session) error { return s.receive(open) })
}

func (s *session) receive(open func(context.Context, File) (Sink, error)) error {
	ready := hexHeader(zrinit, [4]byte{3: canAll})
	if err := s.send(ready); err != nil {
		return err
	}
	inits := 0
	for {
		h, err := s.readHeader()
		if err != nil {
			return err
		}
		switch h.typ {
		case zfile:
			var info []byte
			if info, _, err = s.readSubpacket(h.wide); err == nil {
				s.confirm()
				err = s.receiveFile(ready, parseFile(info), open)
			}
		case zsinit:
			inits++
			err = s.acceptInit(h, inits)
		case zfin:
			return s.goodbye()
		}
		// A repeated ZRQINIT was sent before our answer arrived.
		if err != nil {
			return err
		}
	}
}

// acceptInit answers the nth ZSINIT, whose content does not matter.
func (s *session) acceptInit(h header, n int) error {
	if n > maxInits {
		return errProtocol
	}
	if _, _, err := s.readSubpacket(h.wide); err != nil {
		return err
	}
	return s.send(hexHeader(zack, [4]byte{}))
}

// goodbye answers the ZFIN of sz, which then sends "OO".
func (s *session) goodbye() error {
	if err := s.send(hexHeader(zfin, [4]byte{})); err != nil {
		return err
	}
	prev := byte(0)
	for range goodbyeText {
		err := s.fill(quietAfter)
		if errors.Is(err, ErrTimeout) {
			return nil
		}
		if err != nil {
			return err
		}
		b := s.buf[0]
		if bytes.IndexByte([]byte("O\r\n\x8d\x8a\x11"), b) < 0 {
			return nil // the shell already
		}
		s.buf = s.buf[1:]
		s.seen = append(s.seen, b)
		if b == 'O' && prev == 'O' {
			return nil
		}
		prev = b
	}
	return nil
}

func (s *session) receiveFile(ready []byte, f File, open func(context.Context, File) (Sink, error)) error {
	sink, err := await(s, ready, func(ctx context.Context) (Sink, error) { return open(ctx, f) })
	if errors.Is(err, ErrSkip) {
		return s.send(hexHeader(zskip, [4]byte{}))
	}
	if err == nil {
		err = s.receiveData(sink)
	} else if sink == nil {
		return err
	}
	if cerr := sink.Close(err); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return s.send(ready)
}

func (s *session) receiveData(w io.Writer) error {
	if err := s.send(hexHeader(zrpos, [4]byte{})); err != nil {
		return err
	}
	var at int64
	for {
		h, err := s.readHeader()
		if err != nil {
			return err
		}
		switch {
		case h.typ == zfile:
			// Repeated while the user decided.
			_, _, err = s.readSubpacket(h.wide)
		case h.typ == zdata && h.pos() == at:
			at, err = s.copyFrame(w, h.wide, at)
		case h.typ == zeof && h.pos() == at:
			return nil
		case h.typ == zdata, h.typ == zeof, h.typ == zfin:
			err = errProtocol
		}
		if err != nil {
			return err
		}
	}
}

// copyFrame writes the subpackets of a data frame to w.
func (s *session) copyFrame(w io.Writer, wide bool, at int64) (int64, error) {
	for {
		data, end, err := s.readSubpacket(wide)
		if err == nil {
			_, err = w.Write(data)
		}
		if err != nil {
			return at, err
		}
		if at += int64(len(data)); at > MaxSize {
			return at, errProtocol
		}
		if end == crcQ || end == crcW {
			err = s.send(hexHeader(zack, posArg(at)))
		}
		if err != nil || end == crcE || end == crcW {
			return at, err
		}
	}
}

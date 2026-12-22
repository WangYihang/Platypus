package zmodem

import (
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
	for {
		h, err := s.readHeader()
		if err != nil {
			return err
		}
		switch h.typ {
		case zfile:
			info, _, err := s.readSubpacket(h.wide)
			if err != nil {
				return err
			}
			s.answered = true
			if err := s.receiveFile(ready, parseFile(info), open); err != nil {
				return err
			}
		case zsinit:
			if _, _, err := s.readSubpacket(h.wide); err != nil {
				return err
			}
			if err := s.send(hexHeader(zack, [4]byte{})); err != nil {
				return err
			}
		case zfin:
			s.answered = true
			return s.goodbye()
		}
		// A repeated ZRQINIT was sent before our answer arrived.
	}
}

// goodbye answers the ZFIN of sz, which then sends "OO".
func (s *session) goodbye() error {
	if err := s.send(hexHeader(zfin, [4]byte{})); err != nil {
		return err
	}
	for prev := byte(0); ; {
		for len(s.buf) == 0 {
			if err := s.more(quietAfter); err != nil {
				if errors.Is(err, ErrTimeout) {
					return nil
				}
				return err
			}
		}
		b := s.buf[0]
		if b != 'O' && b&0x7f != '\r' && b&0x7f != '\n' && b != 0x11 {
			return nil // the shell already
		}
		s.buf = s.buf[1:]
		if b == 'O' && prev == 'O' {
			return nil
		}
		prev = b
	}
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
		switch h.typ {
		case zdata:
			if h.pos() != at {
				return errProtocol
			}
			if at, err = s.copyFrame(w, h.wide, at); err != nil {
				return err
			}
		case zeof:
			if h.pos() != at {
				return errProtocol
			}
			return nil
		case zfile:
			// Repeated while the user decided.
			if _, _, err := s.readSubpacket(h.wide); err != nil {
				return err
			}
		case zfin:
			return errProtocol
		}
	}
}

// copyFrame writes the subpackets of a data frame to w.
func (s *session) copyFrame(w io.Writer, wide bool, at int64) (int64, error) {
	for {
		data, end, err := s.readSubpacket(wide)
		if err != nil {
			return at, err
		}
		if _, err := w.Write(data); err != nil {
			return at, err
		}
		if at += int64(len(data)); at > MaxSize {
			return at, errProtocol
		}
		if end == crcQ || end == crcW {
			if err := s.send(hexHeader(zack, posArg(at))); err != nil {
				return at, err
			}
		}
		if end == crcE || end == crcW {
			return at, nil
		}
	}
}

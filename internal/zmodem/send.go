package zmodem

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
)

// Source is one file for rz. Open is called when it is its turn. Done gets
// the outcome: nil, ErrSkip when rz did not want the file, or the error that
// ended it, also one of Open or of an earlier file.
type Source interface {
	Open() (File, error)
	io.Reader
	Done(err error)
}

const (
	blockSize = 1024
	// ackEvery is how often rz is asked to acknowledge, and window how
	// much may be unacknowledged when more is sent. Escaped, all of it can
	// be twice as long, and it must fit the agent's stream: of its 256 KiB
	// nearly half may be read and not yet given back. So a write never
	// blocks, unless the host stopped reading.
	ackEvery = 16 << 10
	window   = 48 << 10
)

// Send gives files to a waiting rz. rest is the output after the start
// header. pick asks the user for them. Send returns the output to show
// next.
func Send(ctx context.Context, link Link, rest []byte, pick func(context.Context) ([]Source, error)) ([]byte, error) {
	return run(ctx, link, rest, func(s *session) error { return s.sendAll(pick) })
}

func (s *session) sendAll(pick func(context.Context) ([]Source, error)) error {
	// rz answers a question for its free space at once and goes on
	// waiting: this shows that it is there.
	probe := hexHeader(zfreecnt, [4]byte{})
	if err := s.send(probe); err != nil {
		return err
	}
	if _, err := s.expect(zack); err != nil {
		return err
	}
	s.confirm()
	files, err := await(s, probe, pick)
	for i, f := range files {
		if err == nil || errors.Is(err, ErrSkip) {
			err = s.sendFile(f, len(files)-i)
		}
		f.Done(err)
	}
	if err != nil && !errors.Is(err, ErrSkip) {
		return err
	}
	if err := s.send(hexHeader(zfin, [4]byte{})); err != nil {
		return err
	}
	if _, err := s.expect(zfin); err != nil {
		return err
	}
	return s.send([]byte("OO"))
}

// expect waits for a header of one of the types; others are late answers.
func (s *session) expect(types ...byte) (header, error) {
	for {
		h, err := s.readHeader()
		if err != nil {
			return h, err
		}
		for _, t := range types {
			if h.typ == t {
				return h, nil
			}
		}
	}
}

func (s *session) sendFile(f Source, left int) error {
	info, err := f.Open()
	if err != nil {
		return err
	}
	name := strings.ReplaceAll(info.Name, "\x00", "")
	// Size, modification time (0: unknown), mode, serial number, files left.
	line := fmt.Sprintf("%s\x00%d 0 0 0 %d\x00", name, info.Size, left)
	if err := s.send(append(binHeader(zfile, [4]byte{}), subpacket([]byte(line), crcW)...)); err != nil {
		return err
	}
	h, err := s.expect(zrpos, zskip)
	if err != nil {
		return err
	}
	if h.typ == zskip {
		return ErrSkip
	}
	if h.pos() != 0 {
		// rz -r wants to resume, which a stream cannot.
		return errors.New("resuming is not supported")
	}
	if err := s.sendData(f, info.Size); err != nil {
		return err
	}
	if err := s.send(hexHeader(zeof, posArg(info.Size))); err != nil {
		return err
	}
	h, err = s.expect(zrinit, zskip, zrpos)
	switch {
	case err != nil:
		return err
	case h.typ == zskip:
		return ErrSkip
	case h.typ == zrpos:
		return errProtocol
	}
	return nil
}

func (s *session) sendData(r io.Reader, size int64) error {
	if size == 0 {
		return nil
	}
	if err := s.send(binHeader(zdata, [4]byte{})); err != nil {
		return err
	}
	var acked int64
	for at := int64(0); at < size; {
		stop := min(at+ackEvery, size)
		out, err := subpackets(r, at, stop, size)
		if err != nil {
			return err
		}
		if err := s.send(out); err != nil {
			return err
		}
		at = stop
		for at < size && at-acked > window {
			if acked, err = s.acknowledged(acked, at); err != nil {
				return err
			}
		}
	}
	return nil
}

// acknowledged waits for how much rz has got: more than before, and no
// more than was sent.
func (s *session) acknowledged(before, sent int64) (int64, error) {
	h, err := s.expect(zack, zrpos, zskip)
	if err == nil && (h.typ != zack || h.pos() <= before || h.pos() > sent) {
		err = errProtocol
	}
	return h.pos(), err
}

// subpackets encodes the bytes from at to stop, read from r.
func subpackets(r io.Reader, at, stop, size int64) ([]byte, error) {
	out := make([]byte, 0, ackEvery*3/2)
	block := make([]byte, blockSize)
	for at < stop {
		n := min(stop-at, blockSize)
		if _, err := io.ReadFull(r, block[:n]); err != nil {
			return nil, err
		}
		at += n
		out = append(out, subpacket(block[:n], endMark(at, stop, size))...)
	}
	return out, nil
}

// endMark closes the subpacket that ends at at.
func endMark(at, stop, size int64) byte {
	switch at {
	case size:
		return crcE
	case stop:
		return crcQ
	}
	return crcG
}

package zmodem

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/WangYihang/Platypus/internal/log"
)

// MaxSize is the largest file the protocol can carry: positions in it have
// 32 bits.
const MaxSize = 1<<32 - 1

// Timing. Variables so that tests need not wait.
var (
	probeTimeout = 2 * time.Second        // for the first answer, in all
	idleTimeout  = 30 * time.Second       // between two answers
	keepAlive    = 15 * time.Second       // while the user decides
	quietAfter   = 700 * time.Millisecond // a canceled sender has stopped
	drainLimit   = 15 * time.Second
)

const (
	// probeText is how much other output may come before the first answer.
	// It is also the limit between two later headers: more than that is a
	// shell that echoes what sz or rz no longer reads.
	probeText = 4096
	// maxSubpacket bounds one subpacket; lrzsz sends at most 8 KiB.
	maxSubpacket = 64 << 10
	// maxProbe is how much output is held back before the first answer.
	maxProbe = 32 << 10
)

// Link is the terminal under a transfer.
type Link interface {
	// Next returns the next output of the host, or ctx's error.
	Next(ctx context.Context) ([]byte, error)
	// Write types bytes into the terminal.
	io.Writer
}

// File describes one file. Its name is as the other side sent it: not
// checked in any way.
type File struct {
	Name string
	Size int64 // -1 when unknown
}

// session is one run of sz or rz.
type session struct {
	ctx  context.Context
	link Link
	buf  []byte // read from link, not consumed
	// seen is the end of what was consumed since the last header, to find
	// the shell's prompt in after a failure. Before the first answer it is
	// all that was consumed: it may turn out to be ordinary output.
	seen     []byte
	answered bool
	probeEnd time.Time // of the wait for the first answer
	heard    time.Time // when the last header came
}

// run runs f as a transfer. It returns the output to show after it: what
// the shell printed once sz or rz had ended. If nothing answered, that is
// all of the output since the start header.
func run(ctx context.Context, link Link, rest []byte, f func(*session) error) ([]byte, error) {
	s := &session{ctx: ctx, link: link, buf: bytes.Clone(rest), probeEnd: time.Now().Add(probeTimeout)}
	err := f(s)
	switch {
	case !s.answered:
		if err != nil {
			s.abort()
		}
		return append(s.seen, s.buf...), err
	case err == nil:
		return bytes.TrimLeft(s.buf, "\r\x8a\x11"), nil
	case errors.Is(err, ErrHostCanceled):
		return lastText(s.drain()), err
	}
	s.abort()
	return lastText(s.drain()), err
}

// abort types the cancel sequence, and clears the line for the case that a
// shell got what was sent.
func (s *session) abort() {
	_, _ = s.link.Write([]byte(strings.Repeat("\x18", 8) + string(rune(killLine))))
}

// drain reads until the host is quiet and returns the end of its output.
func (s *session) drain() []byte {
	tail := append(s.seen, s.buf...)
	limit, cancel := context.WithTimeout(context.Background(), drainLimit)
	defer cancel()
	for {
		ctx, stop := context.WithTimeout(limit, quietAfter)
		p, err := s.link.Next(ctx)
		stop()
		if err != nil {
			return tail
		}
		tail = keepEnd(append(tail, p...), probeText)
	}
}

func keepEnd(b []byte, n int) []byte { return b[max(0, len(b)-n):] }

// lastText is the text at the end of b, at most its last line: after a
// broken transfer that is the shell's prompt.
func lastText(b []byte) []byte {
	b = keepEnd(b, 512)
	start := len(b)
	for start > 0 {
		r, n := utf8.DecodeLastRune(b[:start])
		if r == utf8.RuneError && n <= 1 || r < 0x20 && r != 0x1b && r != '\r' && r != '\a' || r == 0x7f {
			break
		}
		start -= n
	}
	return b[start:]
}

// confirm notes that sz or rz is really there.
func (s *session) confirm() {
	s.answered = true
	s.seen = nil
}

// more reads the next output into buf.
func (s *session) more(timeout time.Duration) error {
	// Next may prefer waiting output to an end that has come.
	if err := s.ctx.Err(); err != nil {
		return err
	}
	if timeout <= 0 {
		return ErrTimeout
	}
	ctx, cancel := context.WithTimeout(s.ctx, timeout)
	defer cancel()
	p, err := s.link.Next(ctx)
	if err != nil {
		if s.ctx.Err() == nil && errors.Is(err, context.DeadlineExceeded) {
			return ErrTimeout
		}
		return err
	}
	s.buf = append(s.buf, p...)
	return nil
}

// fill reads until there is something in buf.
func (s *session) fill(timeout time.Duration) error {
	for len(s.buf) == 0 {
		if err := s.more(timeout); err != nil {
			return err
		}
	}
	return nil
}

func (s *session) readByte() (byte, error) {
	timeout := idleTimeout
	if !s.answered {
		timeout = time.Until(s.probeEnd)
	}
	if err := s.fill(timeout); err != nil {
		return 0, err
	}
	if !s.answered && len(s.seen) >= maxProbe {
		return 0, ErrNoPeer
	}
	b := s.buf[0]
	s.buf = s.buf[1:]
	if s.answered && len(s.seen) >= 2*probeText {
		s.seen = append(s.seen[:0], keepEnd(s.seen, probeText)...)
	}
	s.seen = append(s.seen, b)
	return b, nil
}

// readHeader skips to the next header.
func (s *session) readHeader() (header, error) {
	h, err := s.findHeader()
	if !s.answered && err != nil && s.ctx.Err() == nil {
		return h, ErrNoPeer
	}
	if err == nil {
		if s.answered {
			s.seen = s.seen[:0]
		}
		s.heard = time.Now()
		if h.typ == zcan || h.typ == zabort || h.typ == zferr {
			err = ErrHostCanceled
		}
	}
	return h, err
}

func (s *session) findHeader() (header, error) {
	var prev byte
	cans := 0
	for skipped := 0; skipped <= probeText; skipped++ {
		b, err := s.readByte()
		if err != nil {
			return header{}, err
		}
		if b == dle {
			if cans++; cans >= cansToAbort {
				return header{}, ErrHostCanceled
			}
			continue
		}
		format := byte(0)
		if cans == 1 && prev == pad {
			format = b
		}
		if h, ok, err := s.header(format); ok || err != nil {
			return h, err
		}
		prev, cans = b, 0
	}
	return header{}, errProtocol
}

// header reads a header after its introducer. ok is false when there is
// none, or a damaged one.
func (s *session) header(format byte) (h header, ok bool, err error) {
	if format != bin && format != hexa && format != b32 {
		return header{}, false, nil
	}
	if format == hexa {
		digits := make([]byte, 14)
		for i := range digits {
			b, err := s.readByte()
			if err != nil {
				return header{}, false, err
			}
			digits[i] = b
		}
		h, ok := parseHex(digits)
		return h, ok, nil
	}
	wide := format == b32
	b := make([]byte, 5+sumLen(wide))
	for i := range b {
		x, end, err := s.readEscaped()
		if err != nil || end {
			return header{}, false, err
		}
		b[i] = x
	}
	ok = bytes.Equal(checksum(b[:5], wide), b[5:])
	return header{typ: b[0], arg: [4]byte(b[1:5]), wide: wide}, ok, nil
}

func sumLen(wide bool) int {
	if wide {
		return 4
	}
	return 2
}

// readEscaped reads one byte of a binary header or subpacket. end reports
// the mark that closes a subpacket.
func (s *session) readEscaped() (b byte, end bool, err error) {
	cans := 0
	for {
		if b, err = s.readByte(); err != nil {
			return 0, false, err
		}
		switch {
		case b&0x7f == 0x11 || b&0x7f == 0x13: // XON, XOFF
		case b == dle:
			if cans++; cans >= cansToAbort {
				return 0, false, ErrHostCanceled
			}
		case cans == 0:
			return b, false, nil
		case cans > 1:
			return 0, false, errProtocol
		default:
			return unescape(b)
		}
	}
}

// unescape decodes the byte after a ZDLE.
func unescape(b byte) (byte, bool, error) {
	switch {
	case b >= crcE && b <= crcW:
		return b, true, nil
	case b == 'l':
		return 0x7f, false, nil
	case b == 'm':
		return 0xff, false, nil
	case b&0x60 == 0x40:
		return b ^ 0x40, false, nil
	}
	return 0, false, errProtocol
}

// readSubpacket reads one subpacket and its closing mark.
func (s *session) readSubpacket(wide bool) (data []byte, end byte, err error) {
	for {
		b, isEnd, err := s.readEscaped()
		if err != nil {
			return nil, 0, err
		}
		if isEnd {
			end = b
			break
		}
		if data = append(data, b); len(data) > maxSubpacket {
			return nil, 0, errProtocol
		}
	}
	sum := make([]byte, sumLen(wide))
	for i := range sum {
		b, isEnd, err := s.readEscaped()
		if err != nil {
			return nil, 0, err
		}
		if isEnd {
			return nil, 0, errProtocol
		}
		sum[i] = b
	}
	if !bytes.Equal(checksum(append(data, end), wide), sum) {
		return nil, 0, errProtocol
	}
	return data, end, nil
}

func (s *session) send(b []byte) error {
	_, err := s.link.Write(b)
	return err
}

// await runs decide, which may take as long as the user does, and keeps
// the host from giving up meanwhile by sending ping. The answers to it are
// dropped. If the host ends the transfer as the user decides, the decision
// comes with an error, for the caller to release.
func await[T any](s *session, ping []byte, decide func(context.Context) (T, error)) (T, error) {
	type result struct {
		v   T
		err error
	}
	done := make(chan result, 1)
	ctx, cancel := context.WithCancel(s.ctx)
	go func() {
		var r result
		r.err = log.Guard("file transfer", func() (err error) {
			r.v, err = decide(ctx)
			return err
		})
		done <- r
		cancel()
	}()
	err := s.idle(ctx, ping)
	cancel()
	r := <-done
	if err == nil {
		err = r.err
	}
	return r.v, err
}

// idle keeps the host waiting until ctx ends.
func (s *session) idle(ctx context.Context, ping []byte) error {
	asked := time.Now()
	for {
		wait, cancel := context.WithDeadline(ctx, asked.Add(keepAlive))
		p, err := s.link.Next(wait)
		cancel()
		switch {
		case ctx.Err() != nil:
			s.buf = append(s.buf, p...)
			return nil
		case err == nil:
			s.buf = append(s.buf, p...)
			if err := s.dropAnswers(); err != nil {
				return err
			}
		case !errors.Is(err, context.DeadlineExceeded):
			return err
		case time.Since(s.heard) > idleTimeout+keepAlive:
			return ErrTimeout
		default:
			asked = time.Now()
			if err := s.send(ping); err != nil {
				return err
			}
		}
	}
}

// dropAnswers discards what came while the user decides, noting that the
// host is alive, or that it ended the transfer.
func (s *session) dropAnswers() error {
	if bytes.Contains(s.buf, bytes.Repeat([]byte{dle}, cansToAbort)) {
		return ErrHostCanceled
	}
	if bytes.Contains(s.buf, []byte("*\x18")) {
		s.heard = time.Now()
		s.seen = s.seen[:0]
	}
	s.seen = keepEnd(append(s.seen, s.buf...), probeText)
	s.buf = nil
	return nil
}

// parseFile reads the subpacket of a ZFILE: the name, NUL, then the size
// and more, separated by spaces.
func parseFile(b []byte) File {
	name, info, _ := bytes.Cut(b, []byte{0})
	f := File{Name: string(name), Size: -1}
	info, _, _ = bytes.Cut(info, []byte{0})
	if fields := strings.Fields(string(info)); len(fields) > 0 {
		if n, err := strconv.ParseInt(fields[0], 10, 64); err == nil && n >= 0 {
			f.Size = n
		}
	}
	return f
}

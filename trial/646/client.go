package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"

	"github.com/quic-go/quic-go"
)

// directLink is a direct connection of the client.
type directLink struct {
	conn *quic.Conn
	t    *quic.Transport
	c    *ctl
	to   string
	took time.Duration
}

func (l *directLink) close() {
	_ = l.conn.CloseWithError(0, "")
	_ = l.t.Close()
	_ = l.t.Conn.Close()
	_ = l.c.Close()
}

// connect asks the relay for a session and tries for a direct connection.
func connect(o options) (l *directLink, mine, peers string, err error) {
	c, err := dialRelay(o)
	if err != nil {
		return nil, "", "", err
	}
	defer func() {
		if err != nil {
			_ = c.Close()
		}
	}()
	begin := time.Now()
	if err := c.send(message{T: "connect"}); err != nil {
		return nil, "", "", err
	}
	_ = c.SetReadDeadline(time.Now().Add(o.wait))
	m, err := c.recv()
	if err != nil {
		return nil, "", "", err
	}
	if m.Why == errSecret.Error() {
		return nil, "", "", errSecret
	}
	if m.T != "session" {
		return nil, "", "", errors.New(m.Why)
	}
	p, err := newPuncher(o, 'c', m)
	if err != nil {
		return nil, "", "", err
	}
	pub, cert := identity()
	cands, mapping := p.gather()
	_ = c.send(message{T: "offer", Key: pub, Cands: cands, Mapping: mapping})
	peer, err := c.recv()
	if err != nil || peer.T != "peer" {
		p.keep(nil)
		return nil, mapping, "", errors.New("the host did not answer")
	}
	_ = c.SetReadDeadline(time.Time{})
	ctx, cancel := context.WithTimeout(context.Background(), o.wait)
	defer cancel()
	at, err := p.punch(ctx, peer, mapping)
	punched := time.Since(begin)
	t := p.keep(at)
	if err != nil {
		return nil, mapping, peer.Mapping, err
	}
	conn, err := t.Dial(ctx, at.net(), pinned(cert, peer.Key), quicConfig(o))
	if err != nil {
		_ = t.Close()
		_ = t.Conn.Close()
		return nil, mapping, peer.Mapping, err
	}
	l = &directLink{conn: conn, t: t, c: c, to: kind(at), took: time.Since(begin)}
	event("direct", "punched_ms", punched.Milliseconds(), "ready_ms", time.Since(begin).Milliseconds(),
		"way", l.to, "mine", mapping, "peer", peer.Mapping)
	go func() { // the relay may end the right
		for {
			m, err := c.recv()
			if err != nil {
				return
			}
			if m.T == "end" && !o.deaf {
				event("ended by the relay", "why", m.Why)
				l.close()
			}
		}
	}()
	return l, mapping, peer.Mapping, nil
}

func (p *path) net() net.Addr { return net.UDPAddrFromAddrPort(p.to) }

// kind says how the path goes without naming an address.
func kind(p *path) string {
	switch {
	case p.to.Addr().Is6():
		return "IPv6"
	case p.to.Addr().IsPrivate():
		return "IPv4, local network"
	default:
		return "IPv4"
	}
}

// The race. The direct way starts at the byte where the copy is, while the
// server's goes on, so what was wrong with it costs nothing that had arrived.
// It takes over once it is ahead and clearly faster than the server's was
// alone. Later doubts end it at once: the server's way is known to work.
const (
	enough    = time.Second             // of the server's way alone, to know its speed
	worth     = 15 * time.Second        // a shorter rest is not worth a try
	judge     = 1500 * time.Millisecond // then it has to be faster, over a second
	sure      = 3 * time.Second         // and here ahead: the first bytes are fast on a bad line too
	raceLimit = 5 * time.Second
	faster    = 1.25
	quietFor  = time.Second      // without a byte
	window    = 2 * time.Second  // over which the speed counts later
	pause0    = 15 * time.Second // to the next try, doubled each time; more after a race
)

// lane is one way that brings bytes from an offset on.
type lane struct {
	way    string
	at     int64
	began  time.Time
	chunks chan []byte // closed at the end
	err    error       // then
	stop   func()
	quit   chan struct{}
}

func (cp *copying) lane(way string) *lane {
	l := &lane{way: way, at: cp.off, began: time.Now(), chunks: make(chan []byte, 4), quit: make(chan struct{})}
	event("starts", "way", way, "at", cp.off)
	link, off, size := cp.direct, cp.off, cp.size
	ctx, cancel := context.WithCancel(context.Background())
	l.stop = sync.OnceFunc(func() { cancel(); close(l.quit) })
	go func() {
		defer close(l.chunks)
		r, err := openWay(ctx, cp.o, link, way, off, size)
		if err != nil {
			l.err = err
			return
		}
		defer context.AfterFunc(ctx, func() { _ = r.SetReadDeadline(time.Now()) })()
		defer func() { _ = r.Close() }()
		for off < size {
			b := make([]byte, 128<<10)
			n, err := r.Read(b)
			if n > 0 {
				off += int64(n)
				select {
				case l.chunks <- b[:n]:
				case <-l.quit:
					return
				}
			}
			if err != nil && off < size {
				l.err = err
				return
			}
		}
	}()
	return l
}

type source interface {
	io.ReadCloser
	SetReadDeadline(time.Time) error
}

type stream struct{ *quic.Stream }

func (s stream) Close() error { s.CancelRead(0); return s.Stream.Close() }

func openWay(ctx context.Context, o options, link *directLink, way string, off, size int64) (source, error) {
	if way == "direct" {
		s, err := link.conn.OpenStreamSync(ctx)
		if err != nil {
			return nil, err
		}
		var h [16]byte
		binary.BigEndian.PutUint64(h[:], uint64(off))
		binary.BigEndian.PutUint64(h[8:], uint64(size-off))
		_, err = s.Write(h[:])
		return stream{s}, err
	}
	c, err := dialRelay(o)
	if err != nil {
		return nil, err
	}
	return c, c.send(message{T: "copy", Off: off, N: size - off})
}

// take checks and counts the bytes of a lane; what is beyond the copy is new.
func (cp *copying) take(l *lane, b []byte) error {
	for len(b) > 0 {
		want := pattern(l.at, len(b))
		if !bytes.Equal(want, b[:len(want)]) {
			return errWrong
		}
		l.at += int64(len(want))
		b = b[len(want):]
	}
	if n := l.at - cp.off; n > 0 {
		cp.by[l.way] += n
		cp.off = l.at
	}
	return nil
}

// copying is one copy, from whatever way there is.
type copying struct {
	o           options
	direct      *directLink
	arriving    chan *directLink
	off, size   int64
	by          map[string]int64
	cur, chal   *lane
	relayRate   float64 // bytes a second, of the relay alone
	tries       int
	nextTry     time.Time
	last        time.Time // a byte of cur
	points      []point
	chalPoints  []point
	firstDirect time.Duration
	changes     int
}

type point struct {
	t  time.Time
	at int64
}

func (cp *copying) try() {
	go func() {
		l, mine, peer, err := connect(cp.o)
		if err != nil {
			event("no direct connection", "why", err.Error(), "mine", mine, "peer", peer)
		}
		cp.arriving <- l
	}()
}

// rate of the way in use over the window, 0 if it is too young.
func (cp *copying) rate(over time.Duration) float64 {
	now := time.Now()
	for len(cp.points) > 1 && now.Sub(cp.points[1].t) >= over {
		cp.points = cp.points[1:]
	}
	if len(cp.points) == 0 || now.Sub(cp.points[0].t) < over {
		return 0
	}
	return float64(cp.cur.at-cp.points[0].at) / now.Sub(cp.points[0].t).Seconds()
}

func (cp *copying) use(l *lane) {
	if cp.cur != nil {
		cp.cur.stop()
		cp.changes++
	}
	event("uses", "way", l.way, "at", cp.off)
	cp.cur, cp.chal, cp.last, cp.points = l, nil, time.Now(), nil
}

func (cp *copying) later() {
	cp.nextTry = time.Now().Add(pause0 << cp.tries)
	cp.tries++
}

func (cp *copying) dropDirect() {
	if cp.direct != nil {
		cp.direct.close()
		cp.direct = nil
	}
	cp.later()
}

func (cp *copying) run() error {
	cp.off, cp.by, cp.relayRate, cp.points, cp.tries = 0, map[string]int64{}, 0, nil, 0
	before, begin := cpu(), time.Now()
	cp.nextTry = begin
	way := "relay"
	if cp.direct != nil {
		way = "direct"
	}
	cp.cur, cp.chal = nil, nil
	cp.use(cp.lane(way))
	trying := false
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for cp.off < cp.size {
		var other chan []byte
		if cp.chal != nil {
			other = cp.chal.chunks
		}
		select {
		case b, ok := <-cp.cur.chunks:
			if !ok {
				event("way lost", "way", cp.cur.way, "at", cp.off, "error", fmt.Sprint(cp.cur.err))
				if cp.chal != nil {
					cp.use(cp.chal)
				} else {
					if cp.cur.way == "relay" {
						time.Sleep(200 * time.Millisecond)
					} else {
						cp.dropDirect()
					}
					cp.use(cp.lane("relay"))
				}
				continue
			}
			cp.last = time.Now()
			if err := cp.take(cp.cur, b); err != nil {
				return err
			}
		case b, ok := <-other:
			if !ok {
				if cp.chal.way == "direct" {
					cp.dropDirect()
				}
				cp.chal = nil
				continue
			}
			if err := cp.take(cp.chal, b); err != nil {
				return err
			}
			if cp.chal.at >= cp.size || time.Since(cp.chal.began) > sure && cp.chal.at > cp.cur.at && cp.chalRate() >= faster*cp.relayRate {
				if cp.firstDirect == 0 {
					cp.firstDirect = time.Since(begin)
				}
				cp.use(cp.chal)
			}
		case l := <-cp.arriving:
			trying = false
			if cp.direct = l; l == nil {
				cp.later()
			} else {
				cp.nextTry = time.Now()
			}
		case <-tick.C:
			cp.points = append(cp.points, point{time.Now(), cp.cur.at})
			if cp.chal != nil {
				cp.chalPoints = append(cp.chalPoints, point{time.Now(), cp.chal.at})
			}
			trying = cp.consider(trying)
		}
	}
	cp.cur.stop()
	if cp.chal != nil {
		cp.chal.stop()
	}
	event("done", "bytes", cp.size, "took_ms", time.Since(begin).Milliseconds(), "cpu_ms", (cpu() - before).Milliseconds(),
		"direct_bytes", cp.by["direct"], "relay_bytes", cp.by["relay"], "changes", cp.changes, "direct_after_ms", cp.firstDirect.Milliseconds())
	return nil
}

// chalRate is the speed of the challenger over its last second.
func (cp *copying) chalRate() float64 {
	for len(cp.chalPoints) > 1 && time.Since(cp.chalPoints[1].t) >= time.Second {
		cp.chalPoints = cp.chalPoints[1:]
	}
	if len(cp.chalPoints) == 0 || time.Since(cp.chalPoints[0].t) < time.Second {
		return 0
	}
	return float64(cp.chal.at-cp.chalPoints[0].at) / time.Since(cp.chalPoints[0].t).Seconds()
}

// consider starts and ends races, ten times a second.
func (cp *copying) consider(trying bool) bool {
	now := time.Now()
	if cp.chal != nil {
		if age := now.Sub(cp.chal.began); age > raceLimit || age > judge && cp.chalRate() < faster*cp.relayRate {
			event("was not faster", "mbit", cp.chalRate()*8/1e6, "relay_mbit", cp.relayRate*8/1e6)
			cp.chal.stop()
			cp.chal, cp.points = nil, nil
			cp.tries++
			cp.dropDirect()
		}
		return trying
	}
	if cp.cur.way == "direct" {
		if r := cp.rate(window); now.Sub(cp.last) > quietFor || r > 0 && r < cp.relayRate {
			event("in doubt", "mbit", r*8/1e6, "relay_mbit", cp.relayRate*8/1e6)
			cp.use(cp.lane("relay"))
			cp.tries++
			cp.dropDirect()
		}
		return trying
	}
	if r := cp.rate(enough); r > 0 {
		cp.relayRate = r
	}
	if cp.o.off || trying || cp.relayRate == 0 || now.Before(cp.nextTry) || float64(cp.size-cp.off)/cp.relayRate < worth.Seconds() {
		return trying
	}
	if cp.direct == nil {
		cp.try()
		return true
	}
	cp.chal, cp.chalPoints = cp.lane("direct"), nil
	return false
}

func client(o options) error {
	cp := &copying{o: o, size: o.size, arriving: make(chan *directLink, 1)}
	if o.settle && !o.off {
		cp.try()
		cp.direct = <-cp.arriving
	}
	if err := cp.run(); err != nil {
		return err
	}
	if o.idle > 0 {
		event("pause")
		time.Sleep(o.idle)
		if err := cp.run(); err != nil {
			return err
		}
	}
	if cp.direct != nil {
		time.Sleep(100 * time.Millisecond) // the report of the host
		cp.direct.close()
	}
	return nil
}

package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"time"

	"github.com/quic-go/quic-go"
)

// stall is how long no byte may come before the client takes the other way.
const stall = 2 * time.Second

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

type deadlined interface {
	io.Reader
	SetReadDeadline(time.Time) error
}

// copying is one copy, from whatever way there is.
type copying struct {
	o         options
	direct    *directLink
	arriving  chan *directLink
	failures  int
	off, size int64
	by        map[string]int64
	took      map[string]time.Duration
}

func (cp *copying) try(after time.Duration) {
	if cp.o.off {
		return
	}
	go func() {
		time.Sleep(after)
		l, mine, peer, err := connect(cp.o)
		if err != nil {
			event("no direct connection", "why", err.Error(), "mine", mine, "peer", peer)
		}
		cp.arriving <- l
	}()
}

// source opens the rest of the copy, directly if that is possible.
func (cp *copying) source() (r deadlined, way string, stop func(), err error) {
	if cp.direct != nil {
		ctx, cancel := context.WithTimeout(context.Background(), stall)
		defer cancel()
		s, err := cp.direct.conn.OpenStreamSync(ctx)
		if err != nil {
			return nil, "direct", nil, err
		}
		var h [16]byte
		binary.BigEndian.PutUint64(h[:], uint64(cp.off))
		binary.BigEndian.PutUint64(h[8:], uint64(cp.size-cp.off))
		_, err = s.Write(h[:])
		return s, "direct", func() { s.CancelRead(0); _ = s.Close() }, err
	}
	c, err := dialRelay(cp.o)
	if err != nil {
		return nil, "relay", nil, err
	}
	err = c.send(message{T: "copy", Off: cp.off, N: cp.size - cp.off})
	return c, "relay", func() { _ = c.Close() }, err
}

func (cp *copying) arrived(l *directLink) {
	if l != nil {
		cp.direct, cp.failures = l, 0
		return
	}
	cp.failures++
	cp.try(time.Duration(10*cp.failures) * time.Second)
}

// part copies until the end, an error, or a better way.
func (cp *copying) part() error {
	r, way, stop, err := cp.source()
	if stop != nil {
		defer stop()
	}
	begin, first := time.Now(), cp.off
	defer func() {
		cp.by[way] += cp.off - first
		cp.took[way] += time.Since(begin)
	}()
	if err != nil {
		return err
	}
	b := make([]byte, 256<<10)
	for cp.off < cp.size {
		if cp.direct == nil {
			select {
			case l := <-cp.arriving:
				if cp.arrived(l); l != nil {
					event("moves to the direct connection", "at", cp.off)
					return nil
				}
			default:
			}
		}
		_ = r.SetReadDeadline(time.Now().Add(stall))
		n, err := r.Read(b)
		if first == cp.off && n > 0 {
			event("bytes come", "way", way)
		}
		for g := b[:n]; len(g) > 0; {
			want := pattern(cp.off, len(g))
			if !bytes.Equal(want, g[:len(want)]) {
				return errWrong
			}
			cp.off += int64(len(want))
			g = g[len(want):]
		}
		if err != nil && cp.off < cp.size {
			return err
		}
	}
	return nil
}

func (cp *copying) run() error {
	cp.off, cp.by, cp.took = 0, map[string]int64{}, map[string]time.Duration{}
	before, begin := cpu(), time.Now()
	for cp.off < cp.size {
		had := cp.direct
		err := cp.part()
		if errors.Is(err, errWrong) {
			return err
		}
		if err != nil {
			event("way lost", "at", cp.off, "error", err.Error())
			if had != nil {
				had.close()
				cp.direct = nil
				cp.try(0)
			} else {
				time.Sleep(200 * time.Millisecond)
			}
		}
	}
	ms := time.Since(begin).Milliseconds()
	event("done", "bytes", cp.size, "took_ms", ms, "cpu_ms", (cpu() - before).Milliseconds(),
		"direct_bytes", cp.by["direct"], "direct_mbit", cp.speed("direct"), "relay_bytes", cp.by["relay"], "relay_mbit", cp.speed("relay"))
	return nil
}

// speed is in Mbit/s.
func (cp *copying) speed(way string) float64 {
	if cp.took[way] == 0 {
		return 0
	}
	return float64(int(float64(cp.by[way])*80/cp.took[way].Seconds()/1e6)) / 10
}

func client(o options) error {
	cp := &copying{o: o, size: o.size, arriving: make(chan *directLink, 1)}
	cp.try(0)
	if o.settle && !o.off {
		cp.arrived(<-cp.arriving)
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

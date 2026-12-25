package main

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"sync"
	"time"

	"github.com/quic-go/quic-go"
)

const maxCopy = 10 << 30

// open are the direct connections of the host, by session.
type open struct {
	mu     sync.Mutex
	cancel map[string]context.CancelCauseFunc
	peers  map[string]chan message
}

type ended string

func (e ended) Error() string { return string(e) }

func (d *open) end(id, why string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for k, cancel := range d.cancel {
		if id == "" || id == k {
			cancel(ended(why))
		}
	}
}

// host keeps a connection to the relay, as an agent does.
func host(o options) error {
	d := &open{cancel: map[string]context.CancelCauseFunc{}, peers: map[string]chan message{}}
	var away *time.Timer
	for {
		c, err := dialRelay(o)
		if err == nil {
			if away != nil {
				away.Stop()
			}
			err = d.serve(o, c)
			_ = c.Close()
			away = time.AfterFunc(o.lease, func() { d.end("", "nobody could say that it is still allowed") })
		}
		event("relay lost", "error", err.Error())
		time.Sleep(500 * time.Millisecond)
	}
}

func (d *open) serve(o options, c *ctl) error {
	if err := c.send(message{T: "host"}); err != nil {
		return err
	}
	event("online")
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		for {
			select {
			case <-stop:
				return
			case <-time.After(time.Second):
				_ = c.send(message{T: "ping"})
			}
		}
	}()
	for {
		_ = c.SetReadDeadline(time.Now().Add(4 * time.Second))
		m, err := c.recv()
		if err != nil {
			return err
		}
		switch m.T {
		case "open":
			go relayed(o, m)
		case "session":
			ctx, cancel := context.WithCancelCause(context.Background())
			ch := make(chan message, 1)
			d.mu.Lock()
			d.cancel[m.ID], d.peers[m.ID] = cancel, ch
			d.mu.Unlock()
			go func() {
				d.direct(ctx, o, c, m, ch)
				cancel(nil)
				d.mu.Lock()
				delete(d.cancel, m.ID)
				delete(d.peers, m.ID)
				d.mu.Unlock()
			}()
		case "peer":
			d.mu.Lock()
			ch := d.peers[m.ID]
			d.mu.Unlock()
			if ch != nil {
				select {
				case ch <- m:
				default:
				}
			}
		case "end":
			d.end(m.ID, m.Why)
		}
	}
}

// relayed sends bytes through the relay.
func relayed(o options, m message) {
	c, err := dialRelay(o)
	if err != nil {
		return
	}
	defer func() { _ = c.Close() }()
	if c.send(message{T: "join", ID: m.ID}) == nil {
		_, _ = give(c, m.Off, m.N)
	}
}

func give(w io.Writer, off, n int64) (sent int64, err error) {
	if off < 0 || n < 0 || n > maxCopy {
		return 0, errWrong
	}
	for sent < n {
		k, err := w.Write(pattern(off+sent, int(min(n-sent, 64<<10))))
		sent += int64(k)
		if err != nil {
			return sent, err
		}
	}
	return sent, nil
}

// direct answers one session.
func (d *open) direct(ctx context.Context, o options, c *ctl, m message, peers <-chan message) {
	p, err := newPuncher(o, 'h', m)
	if err != nil {
		return
	}
	pub, cert := identity()
	cands, mapping := p.gather()
	_ = c.send(message{T: "offer", ID: m.ID, Key: pub, Cands: cands, Mapping: mapping})
	var peer message
	try, stop := context.WithTimeout(ctx, o.wait+time.Second)
	defer stop()
	select {
	case peer = <-peers:
	case <-try.Done():
		p.keep(nil)
		return
	}
	at, err := p.punch(try, peer, mapping)
	t := p.keep(at)
	if err != nil {
		return
	}
	defer func() { _ = t.Close(); _ = t.Conn.Close() }()
	l, err := t.Listen(pinned(cert, peer.Key), quicConfig(o))
	if err != nil {
		return
	}
	conn, err := l.Accept(try)
	if err != nil {
		event("nobody came", "error", err.Error())
		return
	}
	event("direct", "session", m.ID)
	go func() {
		<-ctx.Done()
		event("direct connection ended", "why", context.Cause(ctx).Error())
		_ = conn.CloseWithError(1, "ended")
	}()
	for {
		s, err := conn.AcceptStream(ctx)
		if err != nil {
			return
		}
		go giveStream(c, m.ID, s)
	}
}

func giveStream(c *ctl, id string, s *quic.Stream) {
	var h [16]byte
	if _, err := io.ReadFull(s, h[:]); err != nil {
		return
	}
	before, at := cpu(), time.Now()
	n, err := give(s, int64(binary.BigEndian.Uint64(h[:])), int64(binary.BigEndian.Uint64(h[8:])))
	_ = s.Close()
	what := "sent directly"
	if err != nil {
		what += ", cut"
	}
	event("sent", "bytes", n, "cpu_ms", (cpu() - before).Milliseconds(), "took_ms", time.Since(at).Milliseconds())
	_ = c.send(message{T: "report", ID: id, N: n, Why: what})
}

var _ net.Conn = (*ctl)(nil)

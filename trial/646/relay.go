package main

import (
	"crypto/hmac"
	"encoding/hex"
	"io"
	"net"
	"net/netip"
	"sync"
	"time"
)

// session is the right of one client to reach the host once.
type session struct {
	id           string
	token        []byte
	client, host *ctl
}

type relayState struct {
	o        options
	mu       sync.Mutex
	host     *ctl
	sessions map[string]*session
	waiting  map[string]chan *ctl // relayed copies that wait for the host
}

// relay stands in for the server: it decides, passes on candidates and keys,
// says to each side what its address looks like, and carries bytes meanwhile.
func relay(o options) error {
	s := &relayState{o: o, sessions: map[string]*session{}, waiting: map[string]chan *ctl{}}
	l, err := net.Listen("tcp", o.addr)
	if err != nil {
		return err
	}
	port := l.Addr().(*net.TCPAddr).Port
	hostname, _, _ := net.SplitHostPort(o.addr)
	for i := range 2 {
		c, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP(hostname), Port: port + i})
		if err != nil {
			return err
		}
		go s.answerWhere(c)
	}
	event("listening", "port", port)
	for {
		c, err := l.Accept()
		if err != nil {
			return err
		}
		go s.serve(newCtl(c))
	}
}

// answerWhere tells a side of a session its own address. Without a valid
// session there is no answer, and it is as long as the question.
func (s *relayState) answerWhere(c *net.UDPConn) {
	b := make([]byte, 1500)
	for {
		n, from, err := c.ReadFromUDPAddrPort(b)
		if err != nil {
			return
		}
		if n != packetSize || b[0] != where {
			continue
		}
		s.mu.Lock()
		ses := s.sessions[hex.EncodeToString(b[2:10])]
		s.mu.Unlock()
		if ses == nil || !valid(b[:n], ses.token) {
			continue
		}
		from = netip.AddrPortFrom(from.Addr().Unmap(), from.Port())
		_, _ = c.WriteToUDPAddrPort(packet(here, 'r', b[2:10], ses.token, addrBytes(from)), from)
	}
}

func (s *relayState) serve(c *ctl) {
	nonce := hex.EncodeToString(random(16))
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	if c.send(message{T: "nonce", ID: nonce}) != nil {
		_ = c.Close()
		return
	}
	m, err := c.recv()
	if err == nil && !hmac.Equal([]byte(m.Proof), []byte(proof(s.o.secret, nonce))) {
		_ = c.send(message{T: "end", Why: errSecret.Error()})
		err = io.EOF
	}
	if err != nil {
		_ = c.Close()
		return
	}
	m, err = c.recv()
	_ = c.SetDeadline(time.Time{})
	if err != nil {
		_ = c.Close()
		return
	}
	switch m.T {
	case "host":
		s.serveHost(c)
	case "connect":
		s.serveClient(c)
	case "copy": // the client wants bytes through the relay
		s.serveCopy(c, m)
	case "join": // the host brings them
		s.mu.Lock()
		w := s.waiting[m.ID]
		delete(s.waiting, m.ID)
		s.mu.Unlock()
		if w == nil {
			_ = c.Close()
			return
		}
		w <- c
	}
}

func (s *relayState) serveHost(c *ctl) {
	s.mu.Lock()
	if s.host != nil {
		_ = s.host.Close()
	}
	s.host = c
	s.mu.Unlock()
	event("host online")
	for {
		m, err := c.recv()
		if err != nil {
			event("host gone")
			return
		}
		switch m.T {
		case "ping":
			_ = c.send(message{T: "pong"})
		case "offer":
			s.mu.Lock()
			ses := s.sessions[m.ID]
			s.mu.Unlock()
			if ses != nil {
				m.T = "peer"
				_ = ses.client.send(m)
			}
		case "report": // for the activity log
			event("log", "session", m.ID, "sent", m.N, "what", m.Why)
		}
	}
}

func (s *relayState) serveClient(c *ctl) {
	id := random(8)
	ses := &session{id: hex.EncodeToString(id), token: random(32), client: c}
	s.mu.Lock()
	ses.host = s.host
	s.sessions[ses.id] = ses
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.sessions, ses.id)
		s.mu.Unlock()
		_ = c.Close()
	}()
	if ses.host == nil {
		_ = c.send(message{T: "end", Why: "the host is offline"})
		return
	}
	event("log", "session", ses.id, "what", "allowed")
	hello := message{T: "session", ID: ses.id, Token: ses.token}
	_, _ = c.send(hello), ses.host.send(hello)
	end := func(why string) {
		event("log", "session", ses.id, "what", why)
		m := message{T: "end", ID: ses.id, Why: why}
		_, _ = ses.host.send(m), c.send(m)
	}
	if s.o.revoke > 0 {
		t := time.AfterFunc(s.o.revoke, func() { end("revoked") })
		defer t.Stop()
	}
	for {
		m, err := c.recv()
		if err != nil {
			end("client gone")
			return
		}
		if m.T == "offer" {
			m.T, m.ID = "peer", ses.id
			_ = ses.host.send(m)
		}
	}
}

func (s *relayState) serveCopy(c *ctl, m message) {
	defer func() { _ = c.Close() }()
	m.T, m.ID = "open", hex.EncodeToString(random(8))
	w := make(chan *ctl, 1)
	s.mu.Lock()
	h := s.host
	s.waiting[m.ID] = w
	s.mu.Unlock()
	if h == nil || h.send(m) != nil {
		return
	}
	select {
	case from := <-w:
		defer func() { _ = from.Close() }()
		n, _ := io.Copy(c, from)
		event("log", "what", "copied through the relay", "sent", n)
	case <-time.After(5 * time.Second):
	}
}

package relay

import (
	"context"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

const ticket = "a ticket/with:signs"

// guest is a new host in the networks nets.
func (w *world) guest(gateway, ticket string, nets ...string) (net.Conn, error) {
	h := &host{w: w, name: "new", nets: nets}
	g, err := ParseProxyURL(ProxyURL(gateway+":7420", ticket))
	if err != nil {
		w.t.Fatal(err)
	}
	return g.Dial(context.Background(), "another.name:9443", w.dialFrom(h))
}

// echoes tells whether the server is at the other end of c.
func echoes(c net.Conn) bool {
	b := make([]byte, 5)
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := io.WriteString(c, "hello"); err != nil {
		return false
	}
	_, err := io.ReadFull(c, b)
	return err == nil && string(b) == "hello"
}

func TestGuest(t *testing.T) {
	in(t, func(t *testing.T, w *world) {
		w.add("g1", "0", "a").start()
		b := w.add("b1", "a", "b") // reaches the server through g1
		b.start()
		w.settle(time.Minute)
		invite := func(left time.Duration) {
			l := w.list()
			l.Tickets = []Ticket{{Hash: TicketHash(ticket), Left: left}}
			b.relay.Learn(l)
		}
		refused := func(what, ticket string) {
			t.Helper()
			if c, err := w.guest("b1", ticket, "b"); err == nil {
				t.Errorf("%s: let in", what)
				_ = c.Close()
			}
		}

		refused("before there was a ticket", ticket)
		invite(time.Hour)
		refused("another ticket", "x")
		refused("the hash of the ticket", TicketHash(ticket))
		if s, err := w.speakAsNobody(b, "GET /way HTTP/1.1\r\nHost: x\r\n\r\n"); !strings.Contains(s, "403") {
			t.Errorf("a way for nobody: %q, %v", s, err)
		}

		if s, err := w.speakAsNobody(b, "CONNECT x:1 HTTP/1.1\r\nHost: x:1\r\nProxy-Authorization: Basic am9pbjphIHRpY2tldC93aXRoOnNpZ25z\r\n\r\n"); !strings.Contains(s, "200") {
			t.Errorf("as curl asks: %q, %v", s, err)
		}
		c, err := w.guest("b1", ticket, "b")
		if err != nil || !echoes(c) {
			t.Fatalf("not let in: %v", err)
		}
		b.relay.Learn(w.list())
		time.Sleep(time.Second)
		if echoes(c) {
			t.Error("still carried after the server took the ticket back")
		}

		invite(time.Minute)
		if c, err = w.guest("b1", ticket, "b"); err != nil {
			t.Fatal(err)
		}
		time.Sleep(50 * time.Second)
		if !echoes(c) {
			t.Error("ended before its time")
		}
		time.Sleep(11 * time.Second)
		if echoes(c) {
			t.Error("still carried after the ticket's time")
		}
		refused("after its time", ticket)

		invite(time.Hour)
		for i := range mostOfTicket {
			if _, err := w.guest("b1", ticket, "b"); err != nil {
				t.Fatalf("connection %d: %v", i, err)
			}
		}
		refused("more than there is room for", ticket)
		if !w.online("b1") {
			t.Error("the host itself is gone")
		}
	})
}

func TestProxyURL(t *testing.T) {
	g, err := ParseProxyURL(ProxyURL("[fd00::1]:7420", ticket))
	if err != nil || g.Addr != "[fd00::1]:7420" || g.ticket != ticket {
		t.Errorf("%+v, %v", g, err)
	}
	for _, s := range []string{"", "https://10.0.0.1:7420", "http://join:x@10.0.0.1:7420", "https://join:x@10.0.0.1", "https://join:se%zzcret@h:1"} {
		if _, err := ParseProxyURL(s); err == nil || strings.Contains(err.Error(), "cret") {
			t.Errorf("%q: %v", s, err)
		}
	}
}

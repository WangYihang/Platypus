package relay

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// A guest is a new host, which has no certificate yet. Its install command has
// a ticket, and this host knows the ticket's hash for as long as it is good.
// To the guest the relay is a HTTPS proxy as curl knows it, with one goal.
const (
	guestUser    = "join" // as the user name of the proxy
	mostTickets  = 64
	mostGuests   = 64 // connections of all guests
	mostOfTicket = 16 // of one ticket: one command may be for many hosts
)

// Ticket is one that the server gave out.
type Ticket struct {
	Hash string // see TicketHash
	Left time.Duration
}

// TicketHash is what others than the new host know of its ticket.
func TicketHash(ticket string) string {
	h := sha256.Sum256([]byte(ticket))
	return hex.EncodeToString(h[:])
}

// ProxyURL is how a guest is told of the relay at addr.
func ProxyURL(addr, ticket string) string {
	return (&url.URL{Scheme: "https", User: url.UserPassword(guestUser, ticket), Host: addr}).String()
}

// Guest reaches the server through the relay of ProxyURL.
type Guest struct{ Addr, ticket string }

// ParseProxyURL is the reverse of ProxyURL.
func ParseProxyURL(s string) (*Guest, error) {
	u, err := url.Parse(s)
	if err != nil {
		return nil, errors.New("relay: not a URL") // the error of url.Parse has the ticket in it
	}
	ticket, _ := u.User.Password()
	if _, _, err := net.SplitHostPort(u.Host); err != nil || u.Scheme != "https" || ticket == "" {
		return nil, errors.New("relay: want https://" + guestUser + ":TICKET@HOST:PORT")
	}
	return &Guest{Addr: u.Host, ticket: ticket}, nil
}

// Dial connects to server through the relay, by a connection of dial. Who the
// relay is cannot be known yet: what goes through has to prove the server.
func (g *Guest) Dial(ctx context.Context, server string, dial func(context.Context, string) (net.Conn, error)) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, pipeTimeout+requestTimeout)
	defer cancel()
	raw, err := dial(ctx, g.Addr)
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { _ = raw.Close() })
	c := tls.Client(raw, &tls.Config{MinVersion: tls.VersionTLS13, InsecureSkipVerify: true}) //nolint:gosec // G402: see above
	auth := base64.StdEncoding.EncodeToString([]byte(guestUser + ":" + g.ticket))
	resp, err := exchange(ctx, c, &http.Request{
		Method: http.MethodConnect, URL: &url.URL{Opaque: server}, Host: server,
		Header: http.Header{"Proxy-Authorization": {"Basic " + auth}},
	})
	if err == nil && resp.StatusCode != http.StatusOK {
		err = errors.New("relay: the host says " + resp.Status)
	}
	if !stop() && err == nil {
		err = ctx.Err()
	}
	if err != nil {
		_ = raw.Close()
		return nil, err
	}
	return c, nil
}

// guest returns the name that a ticket in req stands for, and until when.
func (r *Relay) guest(req *http.Request) (who string, until time.Time, ok bool) {
	b64, basic := strings.CutPrefix(req.Header.Get("Proxy-Authorization"), "Basic ")
	b, err := base64.StdEncoding.DecodeString(b64)
	ticket, mine := strings.CutPrefix(string(b), guestUser+":")
	if err != nil || !basic || !mine {
		return "", time.Time{}, false
	}
	hash := TicketHash(ticket)
	r.mu.Lock()
	defer r.mu.Unlock()
	until, ok = r.tickets[hash]
	return guestName(hash), until, ok && time.Now().Before(until)
}

func guestName(hash string) string { return "guest " + hash }

func isGuest(who string) bool { return strings.HasPrefix(who, "guest ") }

// takeTickets replaces the tickets, and ends what is carried for those that
// are gone. r.mu is held.
func (r *Relay) takeTickets(l []Ticket) {
	r.tickets = map[string]time.Time{}
	good := map[string]bool{}
	for _, t := range l[:min(len(l), mostTickets)] {
		r.tickets[t.Hash] = time.Now().Add(t.Left)
		good[guestName(t.Hash)] = t.Left > 0
	}
	r.cut(func(p pipe) bool { return isGuest(p.who) && !good[p.who] })
}

// invites tells whether a connection without a certificate is of any use.
func (r *Relay) invites() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, until := range r.tickets {
		if time.Now().Before(until) {
			return r.carry
		}
	}
	return false
}

// guestPlace tells whether there is room for one more: guests never take the
// place of a host. r.mu is held.
func (r *Relay) guestPlace(who string) bool {
	guests := 0
	for w, n := range r.load {
		if isGuest(w) {
			guests += n
		}
	}
	return r.load[who] < mostOfTicket && guests < mostGuests && len(r.pipes) < mostCarried
}

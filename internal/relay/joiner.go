package relay

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"maps"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"slices"
	"time"

	"golang.org/x/net/ipv4"

	"github.com/WangYihang/Platypus/internal/joinkey"
)

// This is the other end of join.go: a new host with a join key.

const (
	lookFor   = 3 * time.Second
	lookEvery = 900 * time.Millisecond
	lookMore  = 300 * time.Millisecond // after the first answer
	mostFound = 8
)

// Look asks the networks of this machine for hosts that know the door, and
// returns up to 8 addresses by chance, so that clones do not all take one.
func Look(ctx context.Context, door []byte) ([]string, error) {
	c, err := net.ListenPacket("udp4", ":0") //nolint:gosec // G102: it asks in all networks
	if err != nil {
		return nil, err
	}
	defer func() { _ = c.Close() }()
	p := ipv4.NewPacketConn(c)
	_ = p.SetMulticastTTL(1)
	packet, nonce := joinkey.Question(door)
	end := time.Now().Add(lookFor)
	found := map[string]bool{}
	for next := time.Now(); ctx.Err() == nil && time.Now().Before(end); {
		if !time.Now().Before(next) {
			askAll(p, packet)
			next = time.Now().Add(lookEvery)
		}
		_ = c.SetReadDeadline(earliest(next, end))
		addr, err := heardFrom(c, door, nonce)
		if errors.Is(err, net.ErrClosed) {
			return nil, err
		}
		if addr != "" && len(found) < 64*mostFound {
			if len(found) == 0 {
				end = earliest(end, time.Now().Add(lookMore))
				next = end // it asks no more
			}
			found[addr] = true
		}
	}
	return someOf(found), ctx.Err()
}

func someOf(found map[string]bool) []string {
	all := slices.Collect(maps.Keys(found))
	rand.Shuffle(len(all), func(i, j int) { all[i], all[j] = all[j], all[i] }) //nolint:gosec // G404: spreads load
	return all[:min(len(all), mostFound)]
}

// heardFrom reads one packet, and returns the address of the host if it is a
// true answer to the question with nonce.
func heardFrom(c net.PacketConn, door, nonce []byte) (string, error) {
	b := make([]byte, 64)
	n, from, err := c.ReadFrom(b)
	if err != nil {
		return "", err
	}
	a, ok := from.(*net.UDPAddr)
	port, mine := joinkey.Answered(door, nonce, b[:n])
	if !ok || !mine {
		return "", nil
	}
	return (&net.TCPAddr{IP: a.IP, Port: int(port)}).String(), nil
}

func earliest(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func askAll(p *ipv4.PacketConn, packet []byte) {
	all, _ := net.Interfaces()
	for _, i := range all {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagMulticast == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		if p.SetMulticastInterface(&i) == nil {
			_, _ = p.WriteTo(packet, nil, &net.UDPAddr{IP: net.ParseIP(searchGroup), Port: searchPort})
		}
	}
}

// Opened is a host that proved that it knows the door.
type Opened struct {
	Server string // the host:port that it passes requests on to
	c      *tls.Conn
	buf    *bufio.Reader
	lim    *io.LimitedReader
}

// Open connects to the host at addr, and both prove that they know the door.
// To anybody else this says only that a new host asks.
func Open(ctx context.Context, addr string, door []byte, dial func(context.Context, string) (net.Conn, error)) (*Opened, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	raw, err := dial(ctx, addr)
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { _ = raw.Close() })
	o, err := open(ctx, raw, door)
	if !stop() && err == nil {
		err = ctx.Err()
	}
	if err != nil {
		_ = raw.Close()
		return nil, errors.Join(err, ctx.Err())
	}
	return o, nil
}

func open(ctx context.Context, raw net.Conn, door []byte) (*Opened, error) {
	c := tls.Client(raw, &tls.Config{
		MinVersion: tls.VersionTLS13, NextProtos: []string{joinkey.ALPN},
		InsecureSkipVerify: true, //nolint:gosec // G402: the proofs below are bound to this connection
	})
	if err := c.HandshakeContext(ctx); err != nil {
		return nil, err
	}
	state := c.ConnectionState()
	if state.NegotiatedProtocol != joinkey.ALPN {
		return nil, errors.New("relay: no host that lets others join")
	}
	proof, err := joinkey.Proof(door, joinkey.NewHost, &state)
	if err != nil {
		return nil, err
	}
	o := &Opened{c: c, lim: &io.LimitedReader{R: c, N: requestMost}}
	o.buf = bufio.NewReader(o.lim)
	resp, _, err := o.exchange(http.MethodGet, http.Header{joinkey.HeaderProof: {proof}}, nil)
	switch {
	case err != nil:
		return nil, err
	case resp.StatusCode == http.StatusServiceUnavailable:
		return nil, errBusy
	case resp.StatusCode != http.StatusOK || !joinkey.Proves(resp.Header.Get(joinkey.HeaderProof), door, joinkey.Host, &state):
		return nil, errors.New("relay: the host does not know the join key")
	}
	o.Server = resp.Header.Get(joinkey.HeaderServer)
	if _, _, err := net.SplitHostPort(o.Server); err != nil {
		return nil, errors.New("relay: the host names no server")
	}
	return o, nil
}

// Send lets the host pass a sealed request on, once, and returns the answer.
func (o *Opened) Send(ctx context.Context, sealed []byte) (status int, body []byte, err error) {
	defer context.AfterFunc(ctx, func() { _ = o.Close() })()
	o.lim.N = joinSayMost + requestMost
	resp, body, err := o.exchange(http.MethodPost, http.Header{}, sealed)
	if err != nil {
		return 0, nil, errors.Join(err, ctx.Err())
	}
	return resp.StatusCode, body, nil
}

func (o *Opened) exchange(method string, h http.Header, body []byte) (*http.Response, []byte, error) {
	req := &http.Request{
		Method: method, URL: &url.URL{Path: joinkey.Path}, Host: "platypus", Header: h,
		ContentLength: int64(len(body)), Body: io.NopCloser(bytes.NewReader(body)),
	}
	if err := req.Write(o.c); err != nil {
		return nil, nil, err
	}
	resp, err := http.ReadResponse(o.buf, req)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	got, err := io.ReadAll(resp.Body)
	return resp, got, err
}

// Close ends the connection.
func (o *Opened) Close() error { return o.c.NetConn().Close() }

package relay

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"time"
)

// Between two hosts there is TLS 1.3 with the certificates of the project, and
// in it one HTTP/1.1 request for each connection: GET /way, or CONNECT.

// errBusy: the neighbour has no way now, or no place. That is no fault.
var errBusy = errors.New("relay: the neighbour cannot carry now")

// What is taken from a neighbour's word: these are added up and multiplied.
const (
	mostRTT  = time.Minute // a link that slow is long given up
	mostLoad = 1 << 20
)

type offer struct {
	Way
	took time.Duration // of the question, about three round trips
}

// ask asks the neighbour at addr for its way, and lets it wait for one.
func (r *Relay) ask(ctx context.Context, addr string, wait time.Duration) (offer, error) {
	return r.question(ctx, addr, "wait="+wait.String())
}

// askNow is ask, but each of the n hosts at most that are on the way asks the
// next one first how many are carried. Else that is as old as their last look,
// and the more the farther it is. Hosts before v2.9.0 answer as to ask.
func (r *Relay) askNow(ctx context.Context, addr string, n int) (offer, error) {
	return r.question(ctx, addr, "now="+strconv.Itoa(n))
}

func (r *Relay) question(ctx context.Context, addr, query string) (offer, error) {
	r.asking(addr)
	o, err := r.askWay(ctx, addr, query)
	r.heard(addr, o.Path, err)
	return o, err
}

func (r *Relay) askWay(ctx context.Context, addr, query string) (offer, error) {
	begin := time.Now()
	c, name, resp, err := r.request(ctx, addr, &http.Request{
		Method: http.MethodGet, URL: &url.URL{Path: "/way", RawQuery: query}, Host: r.cfg.Server(),
	})
	if err != nil {
		return offer{}, err
	}
	defer func() { _ = c.Close() }()
	defer context.AfterFunc(ctx, func() { _ = c.Close() })()
	if err := verdict(resp); err != nil {
		return offer{}, err
	}
	o := offer{took: time.Since(begin)}
	if err := json.NewDecoder(resp.Body).Decode(&o.Way); err != nil {
		return offer{}, err
	}
	if o.next() != name || o.RTT < 0 || o.RTT > mostRTT || o.Load < 0 {
		return offer{}, errors.New("relay: an offer that cannot be")
	}
	o.Load = min(o.Load, mostLoad)
	if o.Server != "" && o.Server != r.cfg.Server() && r.cfg.Heard != nil {
		r.cfg.Heard(o.Server)
	}
	o.addr = addr
	return o, nil
}

// refresh asks the next host how many the way carries now, and by it the n-1
// after that one. n only falls, so no question goes round.
func (r *Relay) refresh(ctx context.Context, n int) {
	r.mu.Lock()
	now := r.now
	r.mu.Unlock()
	if now == nil || now.addr == "" || n <= 0 {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(n)*pipeTimeout/mostHops)
	defer cancel()
	o, err := r.askNow(ctx, now.addr, n-1)
	if err != nil {
		return
	}
	r.measured(func(w *Way) {
		if slices.Equal(o.Path, w.Path) {
			w.Load = o.Load
		}
	})
}

// pipe returns a connection to the server through the neighbour at addr, and
// the hosts on it. before is who asked for it already.
func (r *Relay) pipe(ctx context.Context, addr string, before []string) (net.Conn, []string, error) {
	if addr == "" {
		c, err := r.dial(ctx, r.cfg.Server())
		return c, nil, err
	}
	c, name, resp, err := r.request(ctx, addr, &http.Request{
		Method: http.MethodConnect, URL: &url.URL{Opaque: r.cfg.Server()}, Host: r.cfg.Server(),
		Header: http.Header{"Via": append(slices.Clone(before), r.cfg.Name)},
	})
	if err != nil {
		return nil, nil, err
	}
	path := resp.Header.Values("Path")
	if err = verdict(resp); err == nil && (len(path) == 0 || path[0] != name || len(path) > mostHops) {
		err = errors.New("relay: a path that cannot be")
	}
	if err != nil {
		_ = c.Close()
		return nil, nil, err
	}
	return c, path, nil
}

func verdict(resp *http.Response) error {
	switch resp.StatusCode {
	case http.StatusOK:
		return nil
	case http.StatusServiceUnavailable, http.StatusLoopDetected, http.StatusTooManyRequests:
		return errBusy
	}
	return errors.New("relay: the neighbour says " + resp.Status)
}

// request sends req to the neighbour at addr, and returns the connection, the
// name of who answered and what.
func (r *Relay) request(ctx context.Context, addr string, req *http.Request) (net.Conn, string, *http.Response, error) {
	raw, err := r.dial(ctx, addr)
	if err != nil {
		return nil, "", nil, err
	}
	// Closed and not given a deadline: TLS may still write when it closes.
	stop := context.AfterFunc(ctx, func() { _ = raw.Close() })
	var name string
	c := tls.Client(raw, r.client(&name))
	resp, err := exchange(ctx, c, req)
	if name != "" { // it is there, also if it kept the question until now
		r.saw(addr, name)
	}
	if !stop() && err == nil {
		err = ctx.Err()
	}
	if err != nil {
		_ = raw.Close()
		return nil, "", nil, errors.Join(err, ctx.Err())
	}
	return c, name, resp, nil
}

func exchange(ctx context.Context, c *tls.Conn, req *http.Request) (*http.Response, error) {
	if err := c.HandshakeContext(ctx); err != nil {
		return nil, err
	}
	if err := req.Write(c); err != nil {
		return nil, err
	}
	in := bufio.NewReader(&io.LimitedReader{R: c, N: requestMost})
	resp, err := http.ReadResponse(in, req)
	// The other end of a pipe waits for the first byte from here, as in TLS.
	if err == nil && req.Method == http.MethodConnect && in.Buffered() > 0 {
		err = errors.New("relay: bytes before the first question")
	}
	return resp, err
}

// client is for connections to neighbours. Their name is not known before, so
// the certificate is checked here, against the project alone.
func (r *Relay) client(name *string) *tls.Config {
	return &tls.Config{
		MinVersion:           tls.VersionTLS13,
		InsecureSkipVerify:   true, //nolint:gosec // G402: VerifyConnection checks it, without a host name
		GetClientCertificate: func(*tls.CertificateRequestInfo) (*tls.Certificate, error) { return r.cfg.Certificate() },
		VerifyConnection: func(s tls.ConnectionState) (err error) {
			*name, err = r.verify(s, x509.ExtKeyUsageServerAuth)
			return err
		},
	}
}

func (r *Relay) server() *tls.Config {
	host := r.hostsOnly()
	guests := host.Clone()
	guests.ClientAuth = tls.RequestClientCert
	guests.VerifyConnection = func(s tls.ConnectionState) error {
		if len(s.PeerCertificates) == 0 {
			return nil // it has to show a ticket
		}
		return host.VerifyConnection(s)
	}
	host.GetConfigForClient = func(hello *tls.ClientHelloInfo) (*tls.Config, error) {
		if c, err := r.joinConfig(hello); c != nil || err != nil {
			return c, err
		}
		if r.invites() {
			return guests, nil
		}
		return nil, nil
	}
	return host
}

func (r *Relay) hostsOnly() *tls.Config {
	return &tls.Config{
		MinVersion:             tls.VersionTLS13,
		ClientAuth:             tls.RequireAnyClientCert,
		SessionTicketsDisabled: true, // each connection shows its certificate
		GetCertificate:         func(*tls.ClientHelloInfo) (*tls.Certificate, error) { return r.cfg.Certificate() },
		VerifyConnection: func(s tls.ConnectionState) error {
			_, err := r.verify(s, x509.ExtKeyUsageClientAuth)
			return err
		},
	}
}

// verify returns the name of a host of the project that is not revoked.
func (r *Relay) verify(s tls.ConnectionState, use x509.ExtKeyUsage) (string, error) {
	if len(s.PeerCertificates) == 0 {
		return "", errors.New("relay: no certificate")
	}
	leaf := s.PeerCertificates[0]
	if _, err := leaf.Verify(x509.VerifyOptions{Roots: r.cfg.Roots, KeyUsages: []x509.ExtKeyUsage{use}}); err != nil {
		return "", err
	}
	name, err := r.cfg.NameOf(leaf)
	switch {
	case err != nil:
		return "", err
	case name == "" || name == r.cfg.Name:
		return "", errors.New("relay: the certificate of this host itself")
	case r.isRevoked(name, leaf.SerialNumber):
		return "", errors.New("relay: the certificate of " + name + " was revoked")
	}
	return name, nil
}

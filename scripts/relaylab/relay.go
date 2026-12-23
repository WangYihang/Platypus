//go:build linux

package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"
)

// relay passes connections of hosts on to one server, and to nothing else.
// To its clients it is an HTTP proxy that knows one address: agents, curl,
// wget and PowerShell can all speak to one already. What it passes on is the
// TLS connection between the host and the server.
type relay struct {
	server  string // the only address it connects to, host:port
	most    int    // connections at once
	perHost int    // connections of one address at once
	dial    func(ctx context.Context, network, addr string) (net.Conn, error)
	// meddle, for a hostile relay, wraps the connection to the server.
	meddle func(net.Conn) net.Conn

	mu   sync.Mutex
	open map[string]int
	all  int

	passed, refused atomic.Int64
}

const (
	requestTimeout = 10 * time.Second
	requestMost    = 4 << 10
	// silentMost is how long nothing may come from either side. A link has
	// a sign of life every 30 s.
	silentMost = 3 * time.Minute
)

var errTooMany = errors.New("too many connections")

func (r *relay) serve(l net.Listener) error {
	for {
		c, err := l.Accept()
		if err != nil {
			return err
		}
		go r.handle(c)
	}
}

func (r *relay) handle(in net.Conn) {
	defer func() { _ = in.Close() }()
	from, _, _ := net.SplitHostPort(in.RemoteAddr().String())
	// Counted before anything is read: who only connects takes a place too.
	if err := r.enter(from); err != nil {
		r.refuse(in, from, http.StatusTooManyRequests, err)
		return
	}
	defer r.leave(from)
	_ = in.SetDeadline(time.Now().Add(requestTimeout))
	// The client sends nothing after the request until it is answered.
	req, err := http.ReadRequest(bufio.NewReaderSize(io.LimitReader(in, requestMost), requestMost))
	if err != nil {
		return
	}
	if req.Method != http.MethodConnect || req.Host != r.server {
		r.refuse(in, from, http.StatusForbidden, fmt.Errorf("%s %s: this relay leads to %s only", req.Method, req.Host, r.server))
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
	defer cancel()
	out, err := r.dial(ctx, "tcp", r.server)
	if err != nil {
		r.refuse(in, from, http.StatusBadGateway, err)
		return
	}
	if r.meddle != nil {
		out = r.meddle(out)
	}
	defer func() { _ = out.Close() }()
	if _, err := io.WriteString(in, "HTTP/1.1 200 OK\r\n\r\n"); err != nil {
		return
	}
	_ = in.SetDeadline(time.Time{})
	r.passed.Add(1)
	pass(in, out)
}

func (r *relay) enter(from string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.all >= r.most || r.open[from] >= r.perHost {
		return errTooMany
	}
	r.all++
	r.open[from]++
	return nil
}

func (r *relay) leave(from string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.all--
	if r.open[from]--; r.open[from] == 0 {
		delete(r.open, from)
	}
}

func (r *relay) refuse(in net.Conn, from string, status int, why error) {
	r.refused.Add(1)
	slog.Warn("refused", "from", from, "status", status, "why", why)
	_ = in.SetWriteDeadline(time.Now().Add(time.Second))
	_, _ = fmt.Fprintf(in, "HTTP/1.1 %d %s\r\nContent-Length: 0\r\nConnection: close\r\n\r\n", status, http.StatusText(status))
}

// pass copies between a and b until one side ends or nothing moves any more.
func pass(a, b net.Conn) {
	var last atomic.Int64
	last.Store(time.Now().UnixNano())
	done := make(chan struct{}, 2)
	one := func(dst, src net.Conn) {
		_, _ = io.Copy(dst, seen{src, &last})
		done <- struct{}{}
	}
	go one(a, b)
	go one(b, a)
	tick := time.NewTicker(silentMost / 6)
	defer tick.Stop()
	for {
		select {
		case <-done:
			_ = a.Close()
			_ = b.Close()
			<-done
			return
		case <-tick.C:
			if time.Since(time.Unix(0, last.Load())) > silentMost {
				_ = a.Close()
				_ = b.Close()
			}
		}
	}
}

// seen notes when something was read.
type seen struct {
	io.Reader
	last *atomic.Int64
}

func (s seen) Read(b []byte) (int, error) {
	n, err := s.Reader.Read(b)
	s.last.Store(time.Now().UnixNano())
	return n, err
}

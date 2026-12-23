//go:build linux

package main

import (
	"context"
	"fmt"
	"net"
	"os"
	"strings"
	"sync"
	"time"
)

// turnHostile makes r do what a relay in the wrong hands could.
func (r *relay) turnHostile(how string) error {
	kind, value, _ := strings.Cut(how, "=")
	switch kind {
	case "":
	case "flip": // changes one byte of each connection, a while after its start
		r.meddle = func(c net.Conn) net.Conn { return &flipping{Conn: c, at: 10_000} }
	case "stall": // keeps connections open and passes nothing on any more
		r.meddle = func(c net.Conn) net.Conn { return &stalling{Conn: c, from: time.Now().Add(15 * time.Second)} }
	case "record": // keeps all it passes on
		f, err := os.Create(value)
		if err != nil {
			return err
		}
		var mu sync.Mutex
		r.meddle = func(c net.Conn) net.Conn { return &recording{Conn: c, f: f, mu: &mu} }
	case "to": // leads to another server than the one it was asked for
		dial := r.dial
		r.dial = func(ctx context.Context, network, _ string) (net.Conn, error) { return dial(ctx, network, value) }
	default:
		return fmt.Errorf("no such relay: %s", how)
	}
	return nil
}

type flipping struct {
	net.Conn
	at int
}

func (f *flipping) Read(b []byte) (int, error) {
	n, err := f.Conn.Read(b)
	if f.at >= 0 && f.at < n {
		b[f.at] ^= 1
	}
	f.at -= n
	return n, err
}

type stalling struct {
	net.Conn
	from time.Time
}

func (s *stalling) Read(b []byte) (int, error) {
	n, err := s.Conn.Read(b)
	if time.Now().After(s.from) {
		select {}
	}
	return n, err
}

type recording struct {
	net.Conn
	f  *os.File
	mu *sync.Mutex
}

func (r *recording) Read(b []byte) (int, error) {
	n, err := r.Conn.Read(b)
	r.keep(b[:n])
	return n, err
}

func (r *recording) Write(b []byte) (int, error) {
	r.keep(b)
	return r.Conn.Write(b)
}

func (r *recording) keep(b []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, _ = r.f.Write(b)
}

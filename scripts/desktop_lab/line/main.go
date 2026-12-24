// Command line passes TCP on through a simulated line: a delay each way, a
// rate each way, and a queue of 100 ms. GET /bytes on -stats tells what went
// through. With -ws it takes WebSockets instead, as a direct way to a VNC
// server that the numbers are compared with.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

var up, down atomic.Int64

type piece struct {
	at   time.Time
	data []byte
}

// carry copies src to dst. It stops reading while the queue is full.
func carry(dst io.Writer, src io.Reader, delay time.Duration, rate int, n *atomic.Int64) {
	queue := make(chan piece, 4096)
	go func() {
		defer close(queue)
		var free time.Time // when the line has sent all before
		for {
			buf := make([]byte, 1400)
			k, err := src.Read(buf)
			if err != nil {
				return
			}
			now := time.Now()
			if free.Before(now) {
				free = now
			}
			if rate > 0 {
				free = free.Add(time.Duration(k) * 8 * time.Second / time.Duration(rate))
			}
			n.Add(int64(k))
			queue <- piece{free.Add(delay), buf[:k]}
			if wait := time.Until(free) - 100*time.Millisecond; wait > 0 {
				time.Sleep(wait)
			}
		}
	}()
	for p := range queue {
		time.Sleep(time.Until(p.at))
		if _, err := dst.Write(p.data); err != nil {
			return
		}
	}
	if t, ok := dst.(*net.TCPConn); ok {
		_ = t.CloseWrite()
	}
}

func main() {
	listen, to := flag.String("listen", ":9443", ""), flag.String("to", "", "")
	stats, ws := flag.String("stats", "", ""), flag.Bool("ws", false, "")
	rtt, mbit := flag.Duration("rtt", 0, "both ways together"), flag.Float64("mbit", 0, "0: no limit")
	flag.Parse()
	rate := int(*mbit * 1e6)
	if *stats != "" {
		http.HandleFunc("/bytes", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprintf(w, "%d %d", up.Load(), down.Load()) })
		go func() { log.Fatal(http.ListenAndServe(*stats, nil)) }()
	}
	join := func(a io.ReadWriter) {
		b, err := net.Dial("tcp", *to)
		if err != nil {
			log.Print(err)
			return
		}
		defer b.Close()
		done := make(chan bool, 2)
		go func() { carry(b, a, *rtt/2, rate, &up); done <- true }()
		go func() { carry(a, b, *rtt/2, rate, &down); done <- true }()
		<-done
	}
	if *ws {
		log.Fatal(http.ListenAndServe(*listen, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"desktop"}, InsecureSkipVerify: true})
			if err != nil {
				return
			}
			c.SetReadLimit(-1)
			join(websocket.NetConn(context.Background(), c, websocket.MessageBinary))
			_ = c.CloseNow()
		})))
	}
	l, err := net.Listen("tcp", *listen)
	if err != nil {
		log.Fatal(err)
	}
	for {
		c, err := l.Accept()
		if err != nil {
			log.Fatal(err)
		}
		go func() { defer c.Close(); join(c) }()
	}
}

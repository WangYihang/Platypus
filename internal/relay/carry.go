package relay

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"sync"
	"time"
)

// Serve carries others that connect to l, until l is closed.
func (r *Relay) Serve(l net.Listener) error {
	p := &places{from: map[string]int{}}
	conf := r.server()
	for {
		c, err := l.Accept()
		if errors.Is(err, net.ErrClosed) {
			return nil
		}
		if err != nil { // too many files open, say
			r.log.Warn("relay: accept", "error", err)
			time.Sleep(time.Second)
			continue
		}
		if leave := p.take(c.RemoteAddr()); leave != nil {
			go r.serve(tls.Server(c, conf), leave)
		} else {
			_ = c.Close()
		}
	}
}

// places counts the connections that have not shown yet who they are, so that
// one machine in the network cannot keep all others out.
type places struct {
	mu   sync.Mutex
	all  int
	from map[string]int
}

// take returns the function that gives the place back, nil if there is none.
func (p *places) take(addr net.Addr) (leave func()) {
	from, _, err := net.SplitHostPort(addr.String())
	if err != nil {
		from = addr.String()
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.all >= mostWaiting || p.from[from] >= mostFrom {
		return nil
	}
	p.all++
	p.from[from]++
	return sync.OnceFunc(func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.all--
		if p.from[from]--; p.from[from] == 0 {
			delete(p.from, from)
		}
	})
}

// serve answers one connection. It gives its place back as soon as it is
// carried: from then on other limits hold.
func (r *Relay) serve(in *tls.Conn, leave func()) {
	defer leave()
	defer func() { _ = in.Close() }()
	_ = in.SetDeadline(time.Now().Add(requestTimeout))
	if in.Handshake() != nil {
		return
	}
	who, err := r.verify(in.ConnectionState(), x509.ExtKeyUsageClientAuth)
	if err != nil {
		return
	}
	buf := bufio.NewReader(&io.LimitedReader{R: in, N: requestMost})
	req, err := http.ReadRequest(buf)
	if err != nil {
		return
	}
	switch {
	case req.Method == http.MethodGet && req.URL.Path == "/way":
		r.answer(in, who, req)
	case req.Method == http.MethodConnect && req.Host == r.cfg.Server && buf.Buffered() == 0:
		r.carryFor(in, who, req.Header.Values("Via"), leave)
	default:
		refuse(in, http.StatusForbidden)
	}
}

func refuse(c net.Conn, status int) {
	_, _ = fmt.Fprintf(c, "HTTP/1.1 %d %s\r\nContent-Length: 0\r\n\r\n", status, http.StatusText(status))
}

// answer tells who the way of this host, or waits for one.
func (r *Relay) answer(in net.Conn, who string, req *http.Request) {
	if !r.enter(who) {
		refuse(in, http.StatusTooManyRequests)
		return
	}
	defer r.leave(who)
	wait, _ := time.ParseDuration(req.URL.Query().Get("wait"))
	wait = max(0, min(wait, holdTime))
	_ = in.SetDeadline(time.Now().Add(wait + requestTimeout))
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	go func() { // who hangs up needs no place any more
		_, _ = in.Read(make([]byte, 1))
		cancel()
	}()
	w := r.offered(ctx)
	if w == nil {
		refuse(in, http.StatusServiceUnavailable)
		return
	}
	w.Path = append([]string{r.cfg.Name}, w.Path...)
	b, err := json.Marshal(w)
	if err == nil {
		_, _ = fmt.Fprintf(in, "HTTP/1.1 200 OK\r\nContent-Length: %d\r\n\r\n%s", len(b), b)
	}
}

func (r *Relay) enter(who string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.waiting[who] >= mostWaitOne {
		return false
	}
	r.waiting[who]++
	return true
}

func (r *Relay) leave(who string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.waiting[who]--; r.waiting[who] == 0 {
		delete(r.waiting, who)
	}
}

// carryFor connects in to the server, by the way of this host.
func (r *Relay) carryFor(in net.Conn, who string, before []string, leave func()) {
	if slices.Contains(before, r.cfg.Name) || len(before) >= mostHops {
		refuse(in, http.StatusLoopDetected)
		return
	}
	now, cancel := context.WithCancel(context.Background())
	cancel() // whoever wants to wait asks GET /way
	w := r.offered(now)
	if w == nil {
		refuse(in, http.StatusServiceUnavailable)
		return
	}
	if !r.place(in, pipe{who, w.next()}) {
		refuse(in, http.StatusTooManyRequests)
		return
	}
	defer r.unplace(in, who)
	leave()

	ctx, cancel := context.WithTimeout(context.Background(), pipeTimeout)
	defer cancel()
	out, path, err := r.pipe(ctx, w.addr, before)
	if err != nil {
		status := http.StatusBadGateway
		if errors.Is(err, errBusy) {
			status = http.StatusServiceUnavailable
		}
		refuse(in, status)
		return
	}
	defer func() { _ = out.Close() }()
	h := http.Header{"Path": append([]string{r.cfg.Name}, path...)}
	_, _ = io.WriteString(in, "HTTP/1.1 200 OK\r\n")
	_ = h.Write(in)
	if _, err := io.WriteString(in, "\r\n"); err != nil {
		return
	}
	_ = in.SetDeadline(time.Time{})
	join(in, out)
}

// place counts in as carried, unless there are too many or the way is gone.
func (r *Relay) place(in net.Conn, p pipe) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.pipes) >= mostCarried || r.load[p.who] >= mostOfOne || r.now == nil || r.now.next() != p.next {
		return false
	}
	r.pipes[in] = p
	r.load[p.who]++
	return true
}

func (r *Relay) unplace(in net.Conn, who string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.pipes, in)
	if r.load[who]--; r.load[who] == 0 {
		delete(r.load, who)
	}
}

// join copies both ways until one end is done.
func join(a, b net.Conn) {
	done := make(chan struct{}, 2)
	one := func(to, from net.Conn) {
		_, _ = io.Copy(to, from)
		done <- struct{}{}
	}
	go one(a, b)
	go one(b, a)
	<-done
	// Close may wait for a TLS end that takes nothing; the other must not.
	go func() { _ = a.Close() }()
	_ = b.Close()
	<-done
}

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
	"strconv"
	"sync"
	"time"

	"github.com/WangYihang/Platypus/internal/joinkey"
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
	state := in.ConnectionState()
	if state.NegotiatedProtocol == joinkey.ALPN {
		r.join(in, leave)
		return
	}
	who, err := r.verify(state, x509.ExtKeyUsageClientAuth)
	if err != nil && len(state.PeerCertificates) > 0 {
		return
	}
	buf := bufio.NewReader(&io.LimitedReader{R: in, N: requestMost})
	req, err := http.ReadRequest(buf)
	if err != nil {
		return
	}
	connect := req.Method == http.MethodConnect && buf.Buffered() == 0
	switch {
	case connect && who == "":
		if guest, until, ok := r.guest(req); ok {
			defer time.AfterFunc(time.Until(until), func() { _ = in.Close() }).Stop()
			r.carryFor(in, pipe{who: guest}, leave)
			return
		}
		refuse(in, http.StatusForbidden)
	case connect:
		r.carryFor(in, pipe{who: who, via: req.Header.Values("Via"), cert: state.PeerCertificates[0].SerialNumber}, leave)
	case req.Method == http.MethodGet && req.URL.Path == "/way" && who != "":
		r.answer(in, who, req)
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
	if n, err := strconv.Atoi(req.URL.Query().Get("now")); err == nil {
		r.refresh(context.Background(), min(n, mostHops-1))
	}
	w := r.offered(ctx)
	if w == nil {
		refuse(in, http.StatusServiceUnavailable)
		return
	}
	w.Path, w.Server = append([]string{r.cfg.Name}, w.Path...), r.cfg.Server()
	if wait > 0 && len(w.Path) >= mostHops { // who waits has no way at all
		select {
		case r.needed <- struct{}{}:
		default:
		}
	}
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

// carryFor connects in to the server, by the way of this host. The address
// that was asked for is not looked at: hosts may know the server by other
// names, and nothing leads anywhere else.
func (r *Relay) carryFor(in net.Conn, p pipe, leave func()) {
	before := p.via
	if slices.Contains(before, r.cfg.Name) || len(before) >= mostHops {
		refuse(in, http.StatusLoopDetected)
		return
	}
	if !isGuest(p.who) && (len(before) == 0 || before[len(before)-1] != p.who) {
		refuse(in, http.StatusForbidden)
		return
	}
	now, cancel := context.WithCancel(context.Background())
	cancel() // whoever wants to wait asks GET /way
	w := r.offered(now)
	if w == nil {
		refuse(in, http.StatusServiceUnavailable)
		return
	}
	p.next = w.next()
	if !r.place(in, p) {
		refuse(in, http.StatusTooManyRequests)
		return
	}
	defer r.unplace(in)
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

// place counts in as carried, unless the way is gone or there are too many and
// nobody takes much more than p does.
func (r *Relay) place(in net.Conn, p pipe) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.now == nil || r.now.next() != p.next {
		return false
	}
	if isGuest(p.who) && !r.guestPlace(p.who) {
		return false
	}
	if one := r.load[p.who] >= mostOfOne; one || len(r.pipes) >= mostCarried {
		c := r.greediest(p, one)
		if c == nil {
			return false
		}
		r.log.Info("relay: ended to make room", "neighbour", r.pipes[c].who, "for", p.who)
		r.drop(c)
		go func() { _ = c.Close() }()
	}
	r.pipes[in] = p
	r.load[p.who]++
	return true
}

// greediest returns a connection of the branch that takes most, nil if p's own
// has more than half as many. ofOne looks only at those of p's neighbour. Who
// passed a connection on is said by the neighbour, so names count only within
// that one's share: a liar can hurt nobody but itself by naming others.
func (r *Relay) greediest(p pipe, ofOne bool) io.Closer {
	all := make([]io.Closer, 0, len(r.pipes))
	for c, q := range r.pipes {
		if !ofOne || q.who == p.who {
			all = append(all, c)
		}
	}
	apart := false // from p's own branch
	for hop := 1; hop <= mostHops; hop++ {
		most, branch, own := r.largest(all, hop, hopBack(p.via, hop))
		if !apart && most != hopBack(p.via, hop) {
			if len(branch) <= 2*(own+1) {
				return nil
			}
			apart = true
		}
		all = branch
	}
	if !apart {
		return nil
	}
	return all[0]
}

// largest divides all by the name hop hops back. It returns the largest part,
// and how many are of own. r.mu is held.
func (r *Relay) largest(all []io.Closer, hop int, own string) (most string, part []io.Closer, ofOwn int) {
	parts := map[string][]io.Closer{}
	for _, c := range all {
		n := hopBack(r.pipes[c].via, hop)
		if parts[n] = append(parts[n], c); len(parts[n]) > len(parts[most]) {
			most = n
		}
	}
	return most, parts[most], len(parts[own])
}

// hopBack is the name n hops back in via, "" before the first.
func hopBack(via []string, n int) string {
	if n > len(via) {
		return ""
	}
	return via[len(via)-n]
}

func (r *Relay) unplace(in net.Conn) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.drop(in)
}

// drop forgets c, if it is still there. r.mu is held.
func (r *Relay) drop(c io.Closer) {
	p, ok := r.pipes[c]
	if !ok {
		return
	}
	delete(r.pipes, c)
	if r.load[p.who]--; r.load[p.who] == 0 {
		delete(r.load, p.who)
	}
}

// join copies both ways until one end is done, or neither says anything.
func join(a, b net.Conn) {
	silent := time.AfterFunc(silentMost, func() { _ = b.Close() })
	defer silent.Stop()
	done := make(chan struct{}, 2)
	one := func(to, from net.Conn) {
		_, _ = io.Copy(to, heard{from, silent})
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

// heard puts the timer back at everything that is read.
type heard struct {
	io.Reader
	silent *time.Timer
}

func (h heard) Read(b []byte) (int, error) {
	n, err := h.Reader.Read(b)
	if n > 0 {
		h.silent.Reset(silentMost)
	}
	return n, err
}

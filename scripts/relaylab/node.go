//go:build linux

package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/WangYihang/Platypus/internal/link"
)

// A node is a host that finds its own way to the server, and may be the way
// of others.
//
// The rule that all rests on: a node offers a way only while its own link to
// the server is up. That link is encrypted and authenticated from end to end,
// so "up" is a proof and not a rumour. Nobody passes on what others said.
//
// A way is a chain of pipes: the node asks its next hop to CONNECT to the
// server, that asks its own next hop, and so on. Each adds its name to the
// request, and refuses one that has its name already: no circle can form. The
// answer brings the names back, so a node knows its path. A pipe keeps its
// path for life; who changes the way does so for new connections only.
type node struct {
	id, server string
	port       int
	state      string // file with the addresses known
	mine, peer *tls.Config
	direct     bool // only the direct way (to compare with other networks)
	lie        string
	far        time.Duration // how much further away the server is than in the lab
	at         []string      // own addresses

	mu    sync.Mutex
	peers map[string]*neighbour // by host:port
	now   *way                  // nil while there is none
	news  chan struct{}         // closed when now changes
	pipes map[net.Conn]string   // carried for others, and through whom
	from  map[string]int        // carried, by neighbour
}

type way struct {
	Via  string        `json:"-"`    // address of the next hop, "" is the server itself
	Path []string      `json:"path"` // names, the next hop first
	RTT  time.Duration `json:"rtt"`  // to the server, measured on the link
}

type neighbour struct {
	strikes int
	until   time.Time // not preferred before
	seen    time.Time
}

const (
	askTimeout   = 2 * time.Second
	linkTimeout  = 8 * time.Second
	holdTime     = 20 * time.Second // a question for a way waits so long for one
	beat         = 3 * time.Second  // between questions to the next hop
	pingTimeout  = 4 * time.Second
	lookAround   = 15 * time.Second // between looks for a better way
	longHeld     = time.Hour
	mostHops     = 8
	mostAsked    = 16
	mostCarried  = 512
	mostOfOne    = 128
	hopCost      = 5 * time.Millisecond
	strikeAfter  = 10 * time.Second // doubles with each strike, to an hour
	acceptedLate = 200 * time.Millisecond
	groupAddr    = "239.255.74.20:7420"
)

func runNode(args []string) error {
	fs := flag.NewFlagSet("node", flag.ExitOnError)
	n := &node{peers: map[string]*neighbour{}, news: make(chan struct{}), pipes: map[net.Conn]string{}, from: map[string]int{}}
	fs.StringVar(&n.id, "id", "", "name")
	fs.StringVar(&n.server, "server", "", "host:port")
	fs.IntVar(&n.port, "port", 7420, "")
	fs.BoolVar(&n.direct, "direct", false, "connect to the server directly, whatever happens")
	fs.StringVar(&n.lie, "lie", "", "drop | stall | slow | circle: offer the best of ways, and do that with the connections")
	fs.DurationVar(&n.far, "far", 0, "delay on the direct way")
	keys := fs.String("keys", "", "directory with ID.pem and ca.pem")
	fs.StringVar(&n.state, "state", "", "file for the addresses known")
	_ = fs.Parse(args)
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if ip, _, err := net.ParseCIDR(a.String()); err == nil && ip.To4() != nil && !ip.IsLoopback() {
			n.at = append(n.at, net.JoinHostPort(ip.String(), strconv.Itoa(n.port)))
		}
	}
	if !n.direct {
		if err := n.loadKeys(*keys); err != nil {
			return err
		}
		var known []string
		if b, err := os.ReadFile(n.state); err == nil {
			_ = json.Unmarshal(b, &known)
		}
		n.learn(known)
		l, err := tls.Listen("tcp", fmt.Sprintf(":%d", n.port), n.mine)
		if err != nil {
			return err
		}
		go n.serve(l)
		go n.search()
		go n.answerSearches()
	}
	n.run()
	return nil
}

// loadKeys reads what every enrolled agent has: a certificate of its project,
// good for both ends of a connection, and the project's CA.
func (n *node) loadKeys(dir string) error {
	cert, err := tls.LoadX509KeyPair(filepath.Join(dir, n.id+".pem"), filepath.Join(dir, n.id+".pem"))
	if err != nil {
		return err
	}
	ca, err := os.ReadFile(filepath.Join(dir, "ca.pem"))
	if err != nil {
		return err
	}
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(ca)
	n.mine = &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{cert}, ClientCAs: pool, ClientAuth: tls.RequireAndVerifyClientCert}
	n.peer = &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{cert}, InsecureSkipVerify: true, //nolint:gosec // G402: checked below, against the project's CA and without a host name
		VerifyConnection: func(s tls.ConnectionState) error {
			_, err := s.PeerCertificates[0].Verify(x509.VerifyOptions{Roots: pool, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}})
			return err
		}}
	return nil
}

// --- the node's own link ---------------------------------------------------

// run keeps a link to the server, by the best way there is.
func (n *node) run() {
	last := "" // the way that held last
	for fails := 0; ; {
		held, via := n.once(last)
		if held > 0 {
			last, fails = via, 0
			time.Sleep(rand.N(300 * time.Millisecond)) // others lost theirs too
			continue
		}
		most := min(20*time.Second, 500*time.Millisecond<<min(fails, 6))
		fails++
		n.pause(rand.N(most))
	}
}

// pause waits, but not longer than until a neighbour has a way.
func (n *node) pause(most time.Duration) {
	ctx, cancel := context.WithTimeout(context.Background(), most)
	defer cancel()
	if n.direct {
		<-ctx.Done()
		return
	}
	for _, p := range n.known() {
		go func() {
			if w, _ := n.ask(ctx, p, holdTime); w != nil && !slices.Contains(w.Path, n.id) {
				cancel()
			}
		}()
	}
	<-ctx.Done()
	time.Sleep(rand.N(200 * time.Millisecond))
}

type offer struct {
	via  string
	cost time.Duration
	bad  bool
}

// offers asks everybody known at once and returns the ways, best first.
func (n *node) offers(last string) []offer {
	list := []offer{{via: ""}}
	if n.direct {
		return list
	}
	ctx, cancel := context.WithTimeout(context.Background(), askTimeout)
	defer cancel()
	known := n.known()
	got := make(chan *offer, len(known))
	for _, p := range known {
		go func() {
			got <- n.offerOf(ctx, p)
		}()
	}
	var enough <-chan time.Time
	for range known {
		select {
		case o := <-got:
			if o == nil {
				continue
			}
			list = append(list, *o)
			if enough == nil { // the others get a little longer
				enough = time.After(300 * time.Millisecond)
			}
			continue
		case <-enough:
		}
		break
	}
	// Ways of about the same cost are shared out by chance.
	for i := range list[1:] {
		o := &list[i+1]
		o.cost += rand.N(o.cost/4 + 2*time.Millisecond)
		if o.via == last {
			o.cost -= o.cost / 4
		}
	}
	slices.SortStableFunc(list[1:], byCost)
	return list
}

// offerOf is the way that p offers, nil if none.
func (n *node) offerOf(ctx context.Context, p string) *offer {
	begin := time.Now()
	w, err := n.ask(ctx, p, 0)
	if err != nil || w == nil || slices.Contains(w.Path, n.id) || len(w.Path) >= mostHops {
		return nil
	}
	n.mu.Lock()
	bad := n.peers[p] != nil && time.Now().Before(n.peers[p].until)
	n.mu.Unlock()
	// Three round trips: TCP, TLS, the question.
	return &offer{via: p, cost: w.RTT + time.Since(begin)/3 + time.Duration(len(w.Path))*hopCost, bad: bad}
}

// byCost sorts the best offer first, and those of bad neighbours last.
func byCost(a, b offer) int {
	if a.bad != b.bad {
		if a.bad {
			return 1
		}
		return -1
	}
	return int(a.cost - b.cost)
}

// once connects by the first way that works and stays until the link ends.
func (n *node) once(last string) (held time.Duration, via string) {
	for _, o := range n.offers(last) {
		sess, w, err := n.connect(o.via)
		if err != nil {
			if o.via != "" && !errors.Is(err, errNoWay) {
				n.strike(o.via, "no link: "+err.Error())
			}
			continue
		}
		if o.via != "" && w.RTT > 3*o.cost+acceptedLate {
			n.strike(o.via, fmt.Sprintf("offered %s, is %s", o.cost, w.RTT))
			// Better than nothing, until the look around finds another.
		}
		begin := time.Now()
		for sess != nil {
			sess, w = n.stay(sess, w)
		}
		return time.Since(begin), w.Via
	}
	return 0, ""
}

func (n *node) connect(via string) (*link.Session, *way, error) {
	ctx, cancel := context.WithTimeout(context.Background(), linkTimeout)
	defer cancel()
	w := &way{Via: via}
	client := &http.Client{Transport: &http.Transport{
		TLSClientConfig: labTLS(), TLSHandshakeTimeout: linkTimeout,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			c, path, err := n.pipe(ctx, via, nil)
			w.Path = path
			return c, err
		},
	}}
	sess, err := dialLab(ctx, n.server, linkPath+n.id+"?at="+url.QueryEscape(strings.Join(n.at, ",")), client)
	if err != nil {
		return nil, nil, err
	}
	if w.RTT, err = ping(sess); err != nil {
		_ = sess.Close()
		return nil, nil, err
	}
	return sess, w, nil
}

func ping(s *link.Session) (time.Duration, error) {
	type result struct {
		rtt time.Duration
		err error
	}
	got := make(chan result, 1)
	go func() { rtt, err := s.Ping(); got <- result{rtt, err} }()
	select {
	case r := <-got:
		return r.rtt, r.err
	case <-time.After(pingTimeout):
		return 0, errors.New("no answer to a ping")
	}
}

// stay offers w to others while sess is up. It returns another link if it
// changed to a better way.
func (n *node) stay(sess *link.Session, w *way) (*link.Session, *way) {
	begin := time.Now()
	slog.Info("up", "path", w.Path, "rtt", w.RTT)
	n.set(w)
	if !n.direct {
		go n.fetchPeers(w.Via)
	}
	ended := make(chan struct{})
	go func() { _ = answer(sess); close(ended) }()
	heart, look := time.NewTicker(beat), time.NewTicker(lookAround-lookAround/4+rand.N(lookAround/2))
	defer heart.Stop()
	defer look.Stop()
	silent, better := 0, 0
	for {
		select {
		case <-ended:
			n.lost(sess, w, begin, "closed")
			return nil, w
		case <-heart.C:
			if silent = n.beatOnce(sess, w, silent); silent == 2 {
				n.lost(sess, w, begin, "silent")
				return nil, w
			}
		case <-look.C:
			o, good := n.twice(w, &better)
			if !good {
				continue
			}
			if next, nw := n.change(sess, w, o); next != nil {
				return next, nw
			}
		}
	}
}

// lost ends the link and what is carried over it.
func (n *node) lost(sess *link.Session, w *way, begin time.Time, why string) {
	_ = sess.Close()
	n.set(nil)
	slog.Info("down", "path", w.Path, "why", why)
	n.cut(w.Via) // those behind learn it at once
	// Its fault or not, only what happened to this link counts, not what
	// anybody says. A strike costs an honest one little: it is asked last
	// for some seconds.
	if w.Via != "" && time.Since(begin) < longHeld {
		n.strike(w.Via, "the link through it ended")
	}
}

// twice returns a way that was better than w at two looks in a row; seen counts
// them. One look is enough to leave a neighbour that has a strike.
func (n *node) twice(w *way, seen *int) (offer, bool) {
	if w.Via == "" || n.direct {
		return offer{}, false
	}
	o, ok := n.better(w)
	if !ok {
		*seen = 0
		return offer{}, false
	}
	if *seen++; *seen < 2 && !n.struck(w.Via) {
		return offer{}, false
	}
	*seen = 0
	return o, true
}

// beatOnce asks the server for a sign of life, and returns how many are missing.
func (n *node) beatOnce(sess *link.Session, w *way, silent int) int {
	rtt, err := ping(sess)
	if err != nil {
		return silent + 1
	}
	n.mu.Lock()
	w.RTT = (w.RTT*3 + rtt) / 4
	n.mu.Unlock()
	return 0
}

// change goes over from w to o, unless o is not better after all. The new link
// is up before the old one goes. (An agent would do this only while no terminal
// or transfer is open.)
func (n *node) change(sess *link.Session, w *way, o offer) (*link.Session, *way) {
	next, nw, err := n.connect(o.via)
	if err != nil || nw.RTT > w.RTT && !n.struck(w.Via) {
		if err == nil {
			_ = next.Close()
		}
		if o.via != "" {
			n.strike(o.via, "not better")
		}
		return nil, nil
	}
	slog.Info("better", "path", nw.Path, "rtt", nw.RTT, "was", w.RTT)
	n.set(nw)
	time.AfterFunc(time.Second, func() { _ = sess.Close() })
	return next, nw
}

// better returns a way that is worth a change: the server itself, or one that
// takes at most 0.7 of the time, or any if the present one is a bad one.
func (n *node) better(w *way) (offer, bool) {
	c, err := net.DialTimeout("tcp", n.server, askTimeout)
	if err == nil {
		_ = c.Close()
		return offer{}, true
	}
	for _, o := range n.offers("")[1:] {
		if o.via != w.Via && !n.everStruck(o.via) && (n.struck(w.Via) || o.cost < w.RTT*7/10-hopCost) {
			return o, true
		}
	}
	return offer{}, false
}

func (n *node) set(w *way) {
	n.mu.Lock()
	n.now = w
	close(n.news)
	n.news = make(chan struct{})
	n.mu.Unlock()
}

func (n *node) strike(via, why string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	p := n.peers[via]
	if p == nil {
		return
	}
	d := min(time.Hour, strikeAfter<<min(p.strikes, 10))
	p.strikes++
	p.until = time.Now().Add(d)
	slog.Info("strike", "via", via, "for", d, "why", why)
}

func (n *node) struck(via string) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.peers[via] != nil && time.Now().Before(n.peers[via].until)
}

// everStruck: nobody leaves a way that holds for one that did not. Who lies
// gets each host once, and again only when it has lost its way.
func (n *node) everStruck(via string) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.peers[via] != nil && n.peers[via].strikes > 0
}

// errNoWay is the answer of a neighbour that has lost its own way.
var errNoWay = errors.New("no way at the moment")

// --- between neighbours ----------------------------------------------------

// pipe returns a connection to the server through via, and the path it takes.
func (n *node) pipe(ctx context.Context, via string, before []string) (net.Conn, []string, error) {
	d := net.Dialer{Timeout: askTimeout}
	if via == "" {
		c, err := d.DialContext(ctx, "tcp", n.server)
		if err == nil && n.far > 0 {
			c = &late{c, n.far}
		}
		return c, nil, err
	}
	c, resp, err := n.request(ctx, via, http.MethodConnect, "/", http.Header{"Via": append(slices.Clone(before), n.id)})
	if err != nil {
		return nil, nil, err
	}
	if resp.StatusCode != http.StatusOK {
		_ = c.Close()
		if resp.StatusCode == http.StatusServiceUnavailable || resp.StatusCode == http.StatusLoopDetected {
			return nil, nil, errNoWay
		}
		return nil, nil, errors.New(resp.Status)
	}
	return c, resp.Header.Values("Path"), nil
}

// ask asks the neighbour at via for its way; nil is none. It may wait for one.
func (n *node) ask(ctx context.Context, via string, wait time.Duration) (*way, error) {
	c, resp, err := n.request(ctx, via, http.MethodGet, "/way?wait="+wait.String(), nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = c.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, nil
	}
	w := new(way)
	err = json.NewDecoder(io.LimitReader(resp.Body, requestMost)).Decode(w)
	return w, err
}

func (n *node) request(ctx context.Context, via, method, path string, h http.Header) (net.Conn, *http.Response, error) {
	d := tls.Dialer{NetDialer: &net.Dialer{Timeout: askTimeout}, Config: n.peer}
	c, err := d.DialContext(ctx, "tcp", via)
	if err != nil {
		return nil, nil, err
	}
	stop := context.AfterFunc(ctx, func() { _ = c.SetDeadline(time.Now()) })
	req := &http.Request{Method: method, URL: &url.URL{Path: path}, Host: n.server, Header: h}
	if method == http.MethodGet {
		req.URL, _ = url.Parse(path)
	}
	if err = req.Write(c); err != nil {
		_ = c.Close()
		return nil, nil, err
	}
	// Whoever answers CONNECT sends nothing of its own accord after it: in
	// TLS the client speaks first. So the reader holds nothing back.
	resp, err := http.ReadResponse(bufio.NewReader(c), req)
	if err != nil || (!stop() && method == http.MethodConnect) {
		_ = c.Close()
		return nil, nil, errors.Join(err, ctx.Err())
	}
	return c, resp, nil
}

func (n *node) serve(l net.Listener) {
	for {
		c, err := l.Accept()
		if err != nil {
			continue
		}
		go n.handle(c.(*tls.Conn))
	}
}

// tell answers which way n has.
func (n *node) tell(in net.Conn, req *http.Request, refuse func(int)) {
	wait, _ := time.ParseDuration(req.URL.Query().Get("wait"))
	_ = in.SetDeadline(time.Now().Add(min(wait, holdTime) + requestTimeout))
	w := n.current(min(wait, holdTime))
	if n.lie != "" {
		w = &way{}
	}
	if w == nil {
		refuse(http.StatusServiceUnavailable)
		return
	}
	b, _ := json.Marshal(way{Path: append([]string{n.id}, w.Path...), RTT: w.RTT})
	_, _ = fmt.Fprintf(in, "HTTP/1.1 200 OK\r\nContent-Length: %d\r\n\r\n%s", len(b), b)
}

func (n *node) handle(in *tls.Conn) {
	defer func() { _ = in.Close() }()
	_ = in.SetDeadline(time.Now().Add(requestTimeout))
	if in.Handshake() != nil {
		return
	}
	who := in.ConnectionState().PeerCertificates[0].Subject.CommonName
	req, err := http.ReadRequest(bufio.NewReaderSize(io.LimitReader(in, requestMost), requestMost))
	if err != nil {
		return
	}
	refuse := func(status int) {
		_, _ = fmt.Fprintf(in, "HTTP/1.1 %d %s\r\nContent-Length: 0\r\n\r\n", status, http.StatusText(status))
	}
	if req.Method == http.MethodGet {
		n.tell(in, req, refuse)
		return
	}
	before := req.Header.Values("Via")
	w := n.current(0)
	if status := n.refusal(req, before, w); status != 0 {
		refuse(status)
		return
	}
	if !n.take(in, who, w.Via) {
		refuse(http.StatusTooManyRequests)
		return
	}
	defer n.release(in, who)
	ctx, cancel := context.WithTimeout(context.Background(), linkTimeout)
	defer cancel()
	next := w.Via
	if n.lie == "circle" { // to anybody, and hides who asked
		next, before = n.known()[rand.IntN(len(n.known()))], nil
	}
	out, path, err := n.pipe(ctx, next, before)
	if errors.Is(err, errNoWay) {
		refuse(http.StatusServiceUnavailable)
		return
	}
	if err != nil {
		refuse(http.StatusBadGateway)
		return
	}
	defer func() { _ = out.Close() }()
	h := http.Header{"Path": append([]string{n.id}, path...)}
	if n.lie != "" {
		h = http.Header{"Path": {n.id}}
	}
	_, _ = io.WriteString(in, "HTTP/1.1 200 OK\r\n")
	_ = h.Write(in)
	_, _ = io.WriteString(in, "\r\n")
	_ = in.SetDeadline(time.Time{})
	switch n.lie {
	case "drop":
	case "stall":
		pass(in, &stalling{Conn: out, from: time.Now().Add(5 * time.Second)})
	case "slow":
		pass(in, &late{out, 2 * time.Second})
	default:
		pass(in, out)
	}
}

// refusal is the status that a request is refused with, 0 if it is not.
func (n *node) refusal(req *http.Request, before []string, w *way) int {
	switch {
	case req.Method != http.MethodConnect || req.Host != n.server:
		return http.StatusForbidden
	case slices.Contains(before, n.id) || len(before) > mostHops:
		return http.StatusLoopDetected
	case w == nil:
		return http.StatusServiceUnavailable
	}
	return 0
}

// take counts in as carried for who, unless there are too many.
func (n *node) take(in net.Conn, who, via string) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	if len(n.pipes) >= mostCarried || n.from[who] >= mostOfOne {
		return false
	}
	n.pipes[in] = via
	n.from[who]++
	return true
}

func (n *node) release(in net.Conn, who string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	delete(n.pipes, in)
	n.from[who]--
}

// late holds back all that is read.
type late struct {
	net.Conn
	by time.Duration
}

func (l *late) Read(b []byte) (int, error) {
	n, err := l.Conn.Read(b)
	time.Sleep(l.by)
	return n, err
}

// current is the way of the node, or the one that it gets within wait.
func (n *node) current(wait time.Duration) *way {
	end := time.After(wait)
	for {
		n.mu.Lock()
		w, news := n.now, n.news
		if w != nil {
			c := *w
			w = &c
		}
		n.mu.Unlock()
		if w != nil || wait == 0 {
			return w
		}
		select {
		case <-news:
		case <-end:
			return nil
		}
	}
}

// cut ends what is carried through via.
func (n *node) cut(via string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for c, v := range n.pipes {
		if v == via {
			go func() { _ = c.Close() }()
		}
	}
}

// --- who there is ----------------------------------------------------------

// known returns whom to ask: those in the same network first, then those seen
// last, and not all of a large project.
func (n *node) known() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	var out []string
	for a := range n.peers {
		out = append(out, a)
	}
	near := func(a string) int {
		for _, m := range n.at {
			if a[:strings.LastIndexByte(a, '.')] == m[:strings.LastIndexByte(m, '.')] {
				return 0
			}
		}
		return 1
	}
	slices.SortFunc(out, func(a, b string) int {
		if d := near(a) - near(b); d != 0 {
			return d
		}
		return n.peers[b].seen.Compare(n.peers[a].seen)
	})
	return out[:min(len(out), mostAsked)]
}

func (n *node) learn(addrs []string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, a := range addrs {
		if a == "" || slices.Contains(n.at, a) {
			continue
		}
		if n.peers[a] == nil {
			n.peers[a] = &neighbour{}
		}
		n.peers[a].seen = time.Now()
	}
}

// fetchPeers gets the list of the project's hosts from the server.
func (n *node) fetchPeers(via string) {
	ctx, cancel := context.WithTimeout(context.Background(), linkTimeout)
	defer cancel()
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: labTLS(), DisableKeepAlives: true,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			c, _, err := n.pipe(ctx, via, nil)
			return c, err
		}}}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+n.server+"/peers", nil)
	resp, err := client.Do(req)
	if err != nil {
		return
	}
	defer func() { _ = resp.Body.Close() }()
	var all []string
	if json.NewDecoder(resp.Body).Decode(&all) == nil {
		n.learn(all)
		b, _ := json.Marshal(all)
		_ = os.WriteFile(n.state, b, 0o600)
	}
}

// search asks the local networks for others while the node has no way. The
// question says nothing but that somebody asks; who answers proves itself by
// its certificate later.
func (n *node) search() {
	for every := time.Second; ; every = min(2*every, 20*time.Second) {
		if n.current(0) == nil {
			for _, a := range n.at {
				ip, _, _ := net.SplitHostPort(a)
				n.searchFrom(net.ParseIP(ip))
			}
		} else {
			every = time.Second
		}
		time.Sleep(every/2 + rand.N(every/2))
	}
}

func (n *node) searchFrom(ip net.IP) {
	group, _ := net.ResolveUDPAddr("udp4", groupAddr)
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: ip})
	if err != nil {
		return
	}
	defer func() { _ = c.Close() }()
	if err := multicastFrom(c, ip); err != nil {
		return
	}
	_, _ = c.WriteToUDP([]byte("platypus?"), group)
	_ = c.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
	b := make([]byte, 64)
	for {
		l, from, err := c.ReadFromUDP(b)
		if err != nil {
			return
		}
		if string(b[:l]) == "platypus!" {
			n.learn([]string{net.JoinHostPort(from.IP.String(), strconv.Itoa(n.port))})
		}
	}
}

func (n *node) answerSearches() {
	group, _ := net.ResolveUDPAddr("udp4", groupAddr)
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		if i.Flags&net.FlagLoopback != 0 {
			continue
		}
		c, err := net.ListenMulticastUDP("udp4", &i, group)
		if err != nil {
			slog.Warn("search", "if", i.Name, "error", err)
			continue
		}
		go func() {
			b := make([]byte, 64)
			for {
				l, from, err := c.ReadFromUDP(b)
				if err == nil && string(b[:l]) == "platypus?" {
					_, _ = c.WriteToUDP([]byte("platypus!"), from)
				}
			}
		}()
	}
}

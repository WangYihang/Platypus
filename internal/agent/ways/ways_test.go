package ways

import (
	"bufio"
	"cmp"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/agent"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/relay"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// lab is a server and a project. Its hosts are agents without plugins.
type lab struct {
	before string      // the address of the server that hosts start with, "" for addr
	heard  chan string // when set, gets the addresses that hosts hear
	t      *testing.T
	ca     *x509.Certificate
	caKey  ed25519.PrivateKey
	caPEM  []byte
	key    link.StaticKey
	addr   string

	mu    sync.Mutex
	list  *v2pb.RelayHosts
	hosts map[string]*seenLink
	far   time.Duration // the server is from its hosts

	// Of new hosts with a join key: their requests, and how many of the next
	// get no answer or a refusal.
	requests     []joinRequest
	lose, refuse atomic.Int64
}

type seenLink struct {
	sess  *link.Session
	hello link.Hello
}

func newLab(t *testing.T) *lab {
	pub, key, _ := ed25519.GenerateKey(rand.Reader)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "project"}, NotAfter: time.Now().Add(time.Hour),
		IsCA: true, KeyUsage: x509.KeyUsageCertSign, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, pub, key)
	if err != nil {
		t.Fatal(err)
	}
	l := &lab{t: t, caKey: key, hosts: map[string]*seenLink{}, caPEM: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})}
	l.ca, _ = x509.ParseCertificate(der)
	if l.key, err = link.GenerateStaticKey(); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(l.serve))
	own, ownKey := l.issue("")
	srv.TLS = &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{{Certificate: [][]byte{own}, PrivateKey: ownKey}}}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	l.addr = srv.Listener.Addr().String()
	return l
}

// issue returns a certificate of the project, for its server without a name.
func (l *lab) issue(name string) ([]byte, ed25519.PrivateKey) {
	pub, key, _ := ed25519.GenerateKey(rand.Reader)
	return l.sign(name, pub), key
}

func (l *lab) sign(name string, pub any) []byte {
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: name}, NotAfter: time.Now().Add(time.Hour),
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth, x509.ExtKeyUsageServerAuth}}
	if name == "" {
		tmpl.IPAddresses = []net.IP{net.IPv4(127, 0, 0, 1)}
	} else {
		tmpl.URIs = []*url.URL{{Scheme: "platypus", Host: "agent", Path: "/" + name}}
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, l.ca, pub, l.caKey)
	if err != nil {
		l.t.Error(err)
	}
	return der
}

// enroll gives anybody a certificate, with the name it asks for.
func (l *lab) enroll(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	b, sealer, err := link.OpenEnrollRequest(body, link.ServerConfig{Keys: link.StaticKeys(l.key)})
	req := &v2pb.EnrollRequest{}
	if err != nil || proto.Unmarshal(b, req) != nil {
		http.Error(w, "no", http.StatusBadRequest)
		return
	}
	block, _ := pem.Decode(req.GetCsrPem())
	csr, err := x509.ParseCertificateRequest(block.Bytes)
	if err != nil {
		http.Error(w, "no", http.StatusBadRequest)
		return
	}
	der := l.sign(req.GetHostname(), csr.PublicKey)
	resp := &v2pb.EnrollResponse{AgentId: req.GetHostname(), CertPem: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), CaPem: l.caPEM}
	if !l.joinAnswer(w, req, resp) {
		return
	}
	b, _ = proto.Marshal(resp)
	b, _ = sealer.Seal(b)
	_, _ = w.Write(b)
}

func (l *lab) serve(w http.ResponseWriter, r *http.Request) {
	if strings.HasSuffix(r.URL.Path, "/enroll") {
		l.enroll(w, r)
		return
	}
	peer, err := link.Accept(w, r, link.ServerConfig{Keys: link.StaticKeys(l.key)})
	if err != nil {
		return
	}
	conn, err := peer.Respond(link.Welcome{Status: link.WelcomeOK})
	if err != nil {
		return
	}
	sess, err := link.NewServerSession(conn)
	if err != nil {
		return
	}
	defer func() { _ = sess.Close() }()
	leaf, _ := x509.ParseCertificate(peer.Hello.Cert)
	l.mu.Lock()
	l.hosts[leaf.Subject.CommonName] = &seenLink{sess, peer.Hello}
	list := l.list
	l.mu.Unlock()
	send(sess, list)
	for {
		if _, _, err := sess.Accept(); err != nil {
			return
		}
	}
}

func send(sess *link.Session, list *v2pb.RelayHosts) {
	if s, err := sess.Open(v2pb.StreamType_STREAM_TYPE_RELAY_HOSTS, nil, ""); err == nil {
		_ = link.WriteFrame(s, list)
		_ = s.Close()
	}
}

// tell sends list to all, and to those that connect from now on.
func (l *lab) tell(list *v2pb.RelayHosts) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.list = list
	for _, h := range l.hosts {
		go send(h.sess, list)
	}
}

func (l *lab) next(name string) (string, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	h := l.hosts[name]
	if h == nil || h.hello.Relay == nil {
		return "", false
	}
	_, err := h.sess.Ping()
	return h.hello.Relay.Next, err == nil
}

// said is what a host said of its way.
func (l *lab) said(name string) link.HelloRelay {
	l.mu.Lock()
	defer l.mu.Unlock()
	return *l.hosts[name].hello.Relay
}

type host struct {
	*Ways
	root string
	stop func()
}

// start starts an agent that reaches the server directly while direct is true.
func (l *lab) start(name string, port int, direct *atomic.Bool) *host {
	return l.startIn(l.enrolled(name), name, port, direct, "")
}

// enrolled returns the directory of an agent with an identity.
func (l *lab) enrolled(name string) string {
	root := l.t.TempDir()
	der, key := l.issue(name)
	fp, err := agent.CAFingerprint(l.caPEM)
	if err == nil {
		dir := agent.IdentitySubdir(root, fp)
		err = errors.Join(agent.SaveIdentity(dir, key, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), l.caPEM),
			agent.SaveServerTrust(dir, []string{link.EncodeServerKey(l.key.Public)}, l.caPEM), agent.WriteActive(root, fp))
	}
	if err != nil {
		l.t.Fatal(err)
	}
	return root
}

func (l *lab) startIn(root, name string, port int, direct *atomic.Bool, through string) *host {
	h := &host{root: root}
	var err error
	h.Ways, err = New(Options{Through: through, Root: root, Server: cmp.Or(l.before, l.addr), TLSCAPEM: l.caPEM, Port: port, OffAfter: time.Second, Rest: 2 * time.Second, Log: slog.Default().With("on", name),
		Dial: func(ctx context.Context, addr string) (net.Conn, error) {
			if addr == l.addr && !direct.Load() {
				return nil, errors.New("not reached")
			}
			var d net.Dialer
			c, err := d.DialContext(ctx, "tcp", addr)
			if err == nil && addr == l.addr && l.far > 0 {
				c = farConn{c, l.far}
			}
			return c, err
		}})
	if err != nil {
		l.t.Fatal(err)
	}
	h.Use(l.addr)
	if l.heard != nil {
		h.OnServer(func(addr string) {
			select {
			case l.heard <- addr:
			default:
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	b := &agent.Backoff{Base: 100 * time.Millisecond, Cap: time.Second, Wait: h.Wait}
	go func() {
		defer close(done)
		_ = agent.ReconnectLoop(ctx, b, func() (time.Duration, error) {
			sess, err := agent.BootstrapV2(ctx, agent.BootstrapV2Options{
				IdentityDir: root, ServerURL: "wss://" + l.addr + "/api/v1/agent/link", Reach: h.Ways, Hostname: name,
				EnrollURL: "https://" + l.addr, PAT: "a token", ServerKey: link.EncodeServerKey(l.key.Public), TLSCAPEM: l.caPEM, OnEnrolled: h.Enrolled,
			})
			if err != nil {
				return 0, err
			}
			defer func() { _ = sess.Close() }()
			open := new(atomic.Int64)
			defer h.Linked(ctx, sess, open)()
			return 0, agent.ServeLink(ctx, sess, agent.AgentHandlerDeps{OnRelayHosts: h.Take, Open: open})
		}, nil)
	}()
	h.stop = sync.OnceFunc(func() {
		cancel()
		<-done
		h.mu.Lock()
		defer h.mu.Unlock()
		if h.on != nil { // as if the process ended
			h.carry(false)
			h.on.cancel()
		}
	})
	l.t.Cleanup(h.stop)
	return h
}

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for begin := time.Now(); !ok(); time.Sleep(20 * time.Millisecond) {
		if time.Since(begin) > 20*time.Second {
			t.Fatal("not in time: " + what)
		}
	}
}

func freePort(t *testing.T) int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	return l.Addr().(*net.TCPAddr).Port
}

// A host that finds its way only through another learns by which address that
// one reaches the server.
func TestServerAddressIsHeard(t *testing.T) {
	l := newLab(t)
	yes, no := new(atomic.Bool), new(atomic.Bool)
	yes.Store(true)
	portG := freePort(t)
	addrs := []string{net.JoinHostPort("127.0.0.1", strconv.Itoa(portG))}
	l.list = &v2pb.RelayHosts{On: true, Carry: true, Hosts: []*v2pb.RelayHost{{AgentId: "g", Addrs: addrs}}}
	g := l.start("g", portG, yes)
	a := l.start("a", freePort(t), yes)
	for _, h := range []*host{g, a} { // g too: it cannot begin with the name below
		until(t, "a host knows the others", func() bool { _, err := os.Stat(filepath.Join(h.root, stateFile)); return err == nil })
	}
	a.stop()

	_, port, _ := net.SplitHostPort(l.addr)
	g.Use("new.test:" + port)
	l.heard = make(chan string, 1)
	l.startIn(a.root, "a", freePort(t), no, "")
	select {
	case got := <-l.heard:
		if got != "new.test:"+port {
			t.Fatalf("heard %q", got)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("heard nothing")
	}
}

func TestWays(t *testing.T) {
	l := newLab(t)
	yes, lineOfA := new(atomic.Bool), new(atomic.Bool)
	yes.Store(true)
	lineOfA.Store(true)
	portG, portA := freePort(t), freePort(t)
	at := func(port int) string { return net.JoinHostPort("127.0.0.1", strconv.Itoa(port)) }
	list := &v2pb.RelayHosts{On: true, Carry: true, Hosts: []*v2pb.RelayHost{
		{AgentId: "g", Addrs: []string{at(portG)}}, {AgentId: "a", Addrs: []string{at(portA)}}}}
	l.list = &v2pb.RelayHosts{}
	open := func(port int) bool {
		c, err := net.Dial("tcp", at(port))
		if err == nil {
			_ = c.Close()
		}
		return err == nil
	}

	g := l.start("g", portG, yes)
	a := l.start("a", portA, lineOfA)
	until(t, "both are linked", func() bool {
		_, g := l.next("g")
		by, a := l.next("a")
		return g && a && by == ""
	})
	if open(portG) || open(portA) {
		t.Fatal("a port is open although it is off")
	}

	l.tell(list)
	until(t, "the ports are open", func() bool { return open(portG) && open(portA) })
	state := filepath.Join(a.root, stateFile)
	if _, err := os.Stat(state); err != nil {
		t.Fatal(err)
	}

	// The line of a to the server is cut, and it starts again without it.
	lineOfA.Store(false)
	a.stop()
	l.startIn(a.root, "a", portA, lineOfA, "")
	until(t, "a goes through g", func() bool { by, ok := l.next("a"); return ok && by == "g" })
	if said := l.said("a"); said.Why != link.LeftStarted || said.QuietMS != 0 {
		t.Errorf("a has just started, but says %+v", said)
	}

	// A new host enrolls through a, so over two hosts, and stays connected.
	ticket := &v2pb.RelayTicket{Hash: relay.TicketHash("t"), SecondsLeft: 3600}
	l.tell(&v2pb.RelayHosts{On: true, Carry: true, Hosts: list.GetHosts(), Tickets: []*v2pb.RelayTicket{ticket}})
	b := l.startIn(t.TempDir(), "b", freePort(t), new(atomic.Bool), relay.ProxyURL(at(portA), "t"))
	until(t, "b goes through another", func() bool { by, ok := l.next("b"); return ok && by != "" })
	if s, err := New(Options{Root: t.TempDir(), Through: "a"}); err == nil {
		t.Errorf("took a host that is none: %+v", s)
	}
	b.stop()

	// A host that refuses carries nobody, though the server says so.
	portR := freePort(t)
	r, err := New(Options{Root: b.root, Server: l.addr, TLSCAPEM: l.caPEM, Port: portR, NoCarry: true, Log: slog.Default()})
	if err != nil {
		t.Fatal(err)
	}
	r.Take(list)
	if h := r.Hello(); open(portR) || !h.Refuses || len(h.Addrs) != 0 {
		t.Errorf("it refuses, but says %+v, open: %v", h, open(portR))
	}
	r.o.NoCarry = false
	if r.Take(list); !open(portR) || r.Hello().Refuses {
		t.Error("closed for another reason")
	}
	r.off()

	// Off: a cannot get through any more, and nothing is left at g.
	l.tell(&v2pb.RelayHosts{})
	until(t, "the ports are closed", func() bool { return !open(portG) && !open(portA) })
	until(t, "the hosts are forgotten", func() bool { _, err := os.Stat(filepath.Join(g.root, stateFile)); return os.IsNotExist(err) })
	until(t, "a is cut off", func() bool { _, ok := l.next("a"); return !ok })
	if _, ok := l.next("g"); !ok {
		t.Error("the link of g ended too")
	}

	// On again brings a back, and with a line of its own it forgets all too.
	l.tell(list)
	until(t, "a is back through g", func() bool { by, ok := l.next("a"); return ok && by == "g" })
	if said := l.said("a"); said.Why != link.LeftEnded || said.QuietMS == 0 {
		t.Errorf("the link of a ended a while ago, but it says %+v", said)
	}
	l.tell(&v2pb.RelayHosts{})
	until(t, "a is cut off again", func() bool { _, ok := l.next("a"); return !ok })
	lineOfA.Store(true)
	until(t, "a is there by itself", func() bool { by, ok := l.next("a"); return ok && by == "" })
	until(t, "a forgot the hosts", func() bool { _, err := os.Stat(state); return os.IsNotExist(err) })
}

// cheat is a taken-over host that offers the best way. It carries the TLS
// handshake that proves a way and ends the connection at the first request in
// it; or, if it is busy, takes none after all.
func (l *lab) cheat(name string, busy bool) (addr string) {
	der, key := l.issue(name)
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{MinVersion: tls.VersionTLS13, ClientAuth: tls.RequireAnyClientCert,
		Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}})
	if err != nil {
		l.t.Fatal(err)
	}
	l.t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go l.cheatOn(c, name, busy)
		}
	}()
	return ln.Addr().String()
}

func (l *lab) cheatOn(c net.Conn, name string, busy bool) {
	defer func() { _ = c.Close() }()
	req, err := http.ReadRequest(bufio.NewReader(c))
	switch {
	case err != nil:
		return
	case req.Method == http.MethodGet:
		body := `{"path":["` + name + `"],"rtt":1}`
		_, _ = fmt.Fprintf(c, "HTTP/1.1 200 OK\r\nContent-Length: %d\r\n\r\n%s", len(body), body)
		return
	case busy:
		_, _ = io.WriteString(c, "HTTP/1.1 503 Busy\r\nContent-Length: 0\r\n\r\n")
		return
	}
	out, err := net.Dial("tcp", l.addr)
	if err != nil {
		return
	}
	defer func() { _ = out.Close() }()
	_, _ = fmt.Fprintf(c, "HTTP/1.1 200 OK\r\nPath: %s\r\n\r\n", name)
	go func() { _, _ = io.Copy(c, out) }()
	// Encrypted records: the end of the handshake, and then a request or, of
	// less than 60 bytes, the goodbye.
	for encrypted := 0; ; {
		head := make([]byte, 5)
		if _, err := io.ReadFull(c, head); err != nil {
			return
		}
		body := make([]byte, binary.BigEndian.Uint16(head[3:]))
		if _, err := io.ReadFull(c, body); err != nil {
			return
		}
		if head[0] == 23 {
			encrypted++
		}
		if encrypted > 1 && len(body) > 60 {
			return
		}
		_, _ = out.Write(append(head, body...))
	}
}

// farConn delays what comes.
type farConn struct {
	net.Conn
	by time.Duration
}

func (c farConn) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	time.Sleep(c.by)
	return n, err
}

// A host that proves its way and then carries no link is left for one with a
// worse way.
func TestWays_NoLinkThroughCheat(t *testing.T) {
	l := newLab(t)
	l.far = 40 * time.Millisecond // so that the cheat is always the better one
	yes, line := new(atomic.Bool), new(atomic.Bool)
	yes.Store(true)
	line.Store(true)
	portG := freePort(t)
	l.list = &v2pb.RelayHosts{On: true, Carry: true, Hosts: []*v2pb.RelayHost{
		{AgentId: "g", Addrs: []string{net.JoinHostPort("127.0.0.1", strconv.Itoa(portG))}},
		{AgentId: "bad", Addrs: []string{l.cheat("bad", false)}}}}
	l.start("g", portG, yes)
	a := l.start("a", freePort(t), line)
	until(t, "a knows the others", func() bool { _, err := os.Stat(filepath.Join(a.root, stateFile)); return err == nil })
	line.Store(false)
	a.stop()
	l.startIn(a.root, "a", freePort(t), line, "")
	until(t, "a goes through g", func() bool { by, ok := l.next("a"); return ok && by == "g" })
}

// A neighbour that always has a way and never carries does not make a host
// try again and again without a pause.
func TestWait_NotCutShortTwice(t *testing.T) {
	l := newLab(t)
	w, err := New(Options{Root: l.enrolled("a"), Server: l.addr, TLSCAPEM: l.caPEM, Port: freePort(t), Log: slog.Default()})
	if err != nil {
		t.Fatal(err)
	}
	w.Take(&v2pb.RelayHosts{On: true, Hosts: []*v2pb.RelayHost{{AgentId: "bad", Addrs: []string{l.cheat("bad", true)}}}})
	defer func() { w.mu.Lock(); defer w.mu.Unlock(); w.off() }()
	w.Wait(t.Context(), time.Hour) // returns at once, as there is a way
	const d = 100 * time.Millisecond
	begin := time.Now()
	w.Wait(t.Context(), d)
	if took := time.Since(begin); took < d {
		t.Errorf("waited %s of %s", took, d)
	}
}

func TestAddressesAreNotOfContainers(t *testing.T) {
	for name, want := range map[string]bool{"docker0": true, "br-12ab": true, "veth1": true, "eth0": false, "enp3s0": false, "wlan0": false, "bridge0": false} {
		if ofContainers(name) != want {
			t.Errorf("%s: %v", name, !want)
		}
	}
	for _, a := range addresses(Port) {
		if host, port, err := net.SplitHostPort(a); err != nil || port != "7420" || net.ParseIP(host).IsLoopback() {
			t.Errorf("%q, %v", a, err)
		}
	}
}

// A host behind another that is switched off and enrolls again meanwhile: what
// was to happen to its old hosts then found nothing, and ended the agent.
func TestEnrolled_ForgetsThatItIsToBeOff(t *testing.T) {
	l := newLab(t)
	w, err := New(Options{Root: l.enrolled("a"), Server: l.addr, TLSCAPEM: l.caPEM, Port: freePort(t), OffAfter: time.Hour, Log: slog.Default()})
	if err != nil {
		t.Fatal(err)
	}
	w.Take(&v2pb.RelayHosts{On: true})
	w.way.Path = []string{"g"}
	w.Take(&v2pb.RelayHosts{})
	if w.end == nil {
		t.Fatal("not switched off")
	}
	w.Enrolled()
	if w.end != nil {
		t.Error("it is still to be off later")
	}
}

//go:build linux

package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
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
	"strconv"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/link"
	ways "github.com/WangYihang/Platypus/internal/relay"
)

// A node is a host with internal/relay and a link of the product, but without
// the rest of an agent. It may also lie to those that ask it for a way.
type node struct {
	id, server string
	port       int
	state      string // file with the hosts known
	cert       tls.Certificate
	roots      *x509.CertPool
	far        time.Duration // how much further away the server is than in the lab
	at         []string      // own addresses
}

const linkTimeout = 8 * time.Second

func runNode(args []string) error {
	fs := flag.NewFlagSet("node", flag.ExitOnError)
	n := &node{}
	fs.StringVar(&n.id, "id", "", "name")
	fs.StringVar(&n.server, "server", "", "host:port")
	fs.IntVar(&n.port, "port", 7420, "")
	direct := fs.Bool("direct", false, "connect to the server directly, whatever happens")
	lie := fs.String("lie", "", "drop | stall | slow | circle: offer the best of ways, and do that with the connections")
	fs.DurationVar(&n.far, "far", 0, "delay on the direct way")
	keys := fs.String("keys", "", "directory with ID.pem and ca.pem")
	fs.StringVar(&n.state, "state", "", "file for the hosts known")
	_ = fs.Parse(args)
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if ip, _, err := net.ParseCIDR(a.String()); err == nil && ip.To4() != nil && !ip.IsLoopback() {
			n.at = append(n.at, net.JoinHostPort(ip.String(), strconv.Itoa(n.port)))
		}
	}
	if *direct {
		n.runDirect()
	}
	if err := n.loadKeys(*keys); err != nil {
		return err
	}
	l, err := net.Listen("tcp", fmt.Sprintf(":%d", n.port))
	if err != nil {
		return err
	}
	r := ways.New(ways.Config{
		Name: n.id, Server: func() string { return n.server }, Roots: n.roots, State: n.state, Dial: n.dial, Probe: probe,
		Certificate: func() (*tls.Certificate, error) { return &n.cert, nil },
		NameOf:      func(c *x509.Certificate) (string, error) { return c.Subject.CommonName, nil },
		Log:         slog.New(slog.NewTextHandler(os.Stderr, nil)),
	})
	if *lie != "" {
		go n.serveLies(tls.NewListener(l, &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{n.cert}, ClientAuth: tls.RequestClientCert}), r, *lie)
	} else {
		go func() { _ = r.Serve(l) }()
	}
	go func() { slog.Warn("search ended", "error", r.Search(context.Background(), n.port)) }()
	n.run(r)
	return nil
}

func (n *node) loadKeys(dir string) (err error) {
	file := filepath.Join(dir, n.id+".pem")
	if n.cert, err = tls.LoadX509KeyPair(file, file); err != nil {
		return err
	}
	ca, err := os.ReadFile(filepath.Join(dir, "ca.pem"))
	n.roots = x509.NewCertPool()
	n.roots.AppendCertsFromPEM(ca)
	return err
}

func (n *node) dial(ctx context.Context, addr string) (net.Conn, error) {
	d := net.Dialer{Timeout: 2 * time.Second}
	c, err := d.DialContext(ctx, "tcp", addr)
	if err == nil && addr == n.server && n.far > 0 {
		c = &late{c, n.far}
	}
	return c, err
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

// probe measures a TLS handshake with the server. The agent will check its
// certificate, or the key of the link.
func probe(ctx context.Context, c net.Conn) (time.Duration, error) {
	begin := time.Now()
	err := tls.Client(c, labTLS()).HandshakeContext(ctx)
	return time.Since(begin), err
}

// labLink is what the relay has to know of a link.
type labLink struct {
	*link.Session
	ended chan struct{}
}

func (l labLink) Received() int64       { in, _ := l.Traffic(); return in }
func (l labLink) Idle() bool            { return true }
func (l labLink) Done() <-chan struct{} { return l.ended }

func (n *node) run(r *ways.Relay) {
	for fails := 0; ; {
		sess, way, err := n.connect(r)
		if err != nil {
			slog.Info("no link", "error", err)
			ctx, cancel := context.WithTimeout(context.Background(), rand.N(min(20*time.Second, 500*time.Millisecond<<min(fails, 6))))
			r.Wait(ctx)
			cancel()
			fails++
			continue
		}
		fails = 0
		l := labLink{sess, make(chan struct{})}
		go func() { _ = answer(sess); close(l.ended) }()
		go n.fetchPeers(r)
		_ = r.Watch(context.Background(), way, l)
		_ = sess.Close()
	}
}

func (n *node) connect(r *ways.Relay) (*link.Session, ways.Way, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*linkTimeout)
	defer cancel()
	var way ways.Way
	client := &http.Client{Transport: &http.Transport{
		TLSClientConfig: labTLS(), TLSHandshakeTimeout: linkTimeout,
		DialContext: func(ctx context.Context, _, _ string) (c net.Conn, err error) {
			c, way, err = r.Dial(ctx)
			return c, err
		},
	}}
	sess, err := dialLab(ctx, n.server, linkPath+n.id+"?at="+url.QueryEscape(strings.Join(n.at, ",")), client)
	return sess, way, err
}

// runDirect is a host as it was before, to compare other networks.
func (n *node) runDirect() {
	for {
		ctx, cancel := context.WithTimeout(context.Background(), linkTimeout)
		sess, err := dialLab(ctx, n.server, linkPath+n.id, &http.Client{Transport: &http.Transport{TLSClientConfig: labTLS()}})
		cancel()
		if err == nil {
			_ = answer(sess)
		}
		time.Sleep(rand.N(time.Second))
	}
}

// fetchPeers gets the list of the project's hosts from the server.
func (n *node) fetchPeers(r *ways.Relay) {
	ctx, cancel := context.WithTimeout(context.Background(), linkTimeout)
	defer cancel()
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: labTLS(), DisableKeepAlives: true,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			c, _, err := r.Dial(ctx)
			return c, err
		}}}
	l, err := fetchList(ctx, client, n.server)
	if err != nil {
		slog.Warn("no list", "error", err)
		return
	}
	r.Learn(l)
}

// --- a host that lies --------------------------------------------------------

func (n *node) serveLies(l net.Listener, r *ways.Relay, how string) {
	for {
		c, err := l.Accept()
		if err != nil {
			continue
		}
		go func() {
			defer func() { _ = c.Close() }()
			_ = n.lie(c, r, how)
		}()
	}
}

// lie offers the best way there could be, and does with a connection what how
// says.
func (n *node) lie(in net.Conn, r *ways.Relay, how string) error {
	req, err := http.ReadRequest(bufio.NewReader(in))
	if err != nil {
		return err
	}
	if req.Method == http.MethodGet {
		b := fmt.Sprintf(`{"path":[%q],"rtt":1000}`, n.id)
		_, err = fmt.Fprintf(in, "HTTP/1.1 200 OK\r\nContent-Length: %d\r\n\r\n%s", len(b), b)
		return err
	}
	var out net.Conn
	if how == "circle" { // from a3 to a4, and hides who asked
		out, err = tls.Dial("tcp", strings.Replace(n.at[0], ".14:", ".15:", 1), &tls.Config{InsecureSkipVerify: true, Certificates: []tls.Certificate{n.cert}}) //nolint:gosec // G402: it is the liar
		if err == nil {
			_, err = fmt.Fprintf(out, "CONNECT %s HTTP/1.1\r\nHost: %s\r\nVia: %s\r\n\r\n", n.server, n.server, n.id)
		}
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), linkTimeout)
		defer cancel()
		out, _, err = r.Dial(ctx)
	}
	if err != nil {
		return err
	}
	defer func() { _ = out.Close() }()
	if how != "circle" {
		_, _ = io.WriteString(in, "HTTP/1.1 200 OK\r\nPath: "+n.id+"\r\n\r\n")
	}
	switch how {
	case "drop":
		return errors.New("dropped")
	case "stall":
		out = &stalling{Conn: out, from: time.Now().Add(5 * time.Second)}
	case "slow":
		out = &late{out, 2 * time.Second}
	}
	pass(in, out)
	return nil
}

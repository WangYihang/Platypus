//go:build linux

package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/WangYihang/Platypus/internal/agent"
	"github.com/WangYihang/Platypus/internal/link"
	ways "github.com/WangYihang/Platypus/internal/relay"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// The fleet uses the product's own link (TLS, WebSocket, Noise, yamux and its
// budget) and its own waiting between connects. Only the server behind the
// links is one that measures.

// labKey is the server's link key: no secret, both sides are the lab.
var labKey = bytes.Repeat([]byte{7}, 32)

const (
	streamEcho = "echo"
	streamBulk = "bulk"
	linkPath   = "/link/"
	relayPath  = "/relay"
)

func dialLab(ctx context.Context, addr, path string, client *http.Client) (*link.Session, error) {
	key, err := link.StaticKeyFromPrivate(labKey)
	if err != nil {
		return nil, err
	}
	own, err := link.GenerateStaticKey()
	if err != nil {
		return nil, err
	}
	return link.Dial(ctx, link.DialOptions{URL: "wss://" + addr + path, HTTPClient: client, ServerKey: key.Public, Static: own, Host: "lab"})
}

func labTLS() *tls.Config { return &tls.Config{InsecureSkipVerify: true} } //nolint:gosec // G402: the lab's own server

// --- hosts ---------------------------------------------------------------

// runHosts is many hosts in one process, each with an address of its own.
// They try the relays in turn, the last good one first.
func runHosts(args []string) error {
	fs := flag.NewFlagSet("hosts", flag.ExitOnError)
	n := fs.Int("n", 100, "hosts")
	server := fs.String("server", "", "host:port")
	relays := fs.String("relays", "", "host:port,…")
	_ = fs.Parse(args)
	list := strings.Split(*relays, ",")
	for i := range *n {
		go func() {
			from := &net.TCPAddr{IP: net.IPv4(10, 2, 0, byte(101+i))}
			at := 0
			_ = agent.ReconnectLoop(context.Background(), agent.NewBackoff(), func() (time.Duration, error) {
				begin := time.Now()
				client := &http.Client{Transport: &http.Transport{
					Proxy:           http.ProxyURL(&url.URL{Scheme: "http", Host: list[at%len(list)]}),
					DialContext:     (&net.Dialer{LocalAddr: from, Timeout: 5 * time.Second}).DialContext,
					TLSClientConfig: labTLS(),
				}}
				sess, err := dialLab(context.Background(), *server, fmt.Sprint(linkPath, i), client)
				if err != nil {
					at++
					return 0, err
				}
				err = answer(sess)
				at++
				return time.Since(begin), err
			}, func(err error, next time.Duration) { slog.Info("host", "i", i, "error", err, "next", next) })
		}()
	}
	select {}
}

// answer serves the streams that the server opens.
func answer(sess *link.Session) error {
	defer func() { _ = sess.Close() }()
	for {
		hdr, st, err := sess.Accept()
		if err != nil {
			return err
		}
		go func() {
			defer func() { _ = st.Close() }()
			if string(hdr.GetMetadata()) == streamEcho {
				_, _ = io.Copy(st, st)
				return
			}
			b := make([]byte, 32<<10)
			_, _ = rand.Read(b)
			for {
				if _, err := st.Write(b); err != nil {
					return
				}
			}
		}()
	}
}

// --- server --------------------------------------------------------------

type labServer struct {
	key    link.StaticKey
	mu     sync.Mutex
	links  map[string]*link.Session
	came   map[string]time.Time
	at     map[string]string   // host → its addresses
	pulses map[string]*pulseOf // not nil: ask hosts for signs of life
}

// streams is a listener for connections that arrive as streams of a relay.
type streams struct {
	net.Listener
	conns chan net.Conn
}

func (s streams) Accept() (net.Conn, error) { return <-s.conns, nil }

// patient makes an expired deadline of a stream temporary, as that of a TCP
// connection is. TLS takes one that is not for the end of the connection,
// and the HTTP server sets one to hand a connection over to a WebSocket.
type patient struct{ net.Conn }

func (p patient) Read(b []byte) (int, error) {
	n, err := p.Conn.Read(b)
	if ne, ok := errors.AsType[net.Error](err); ok && ne.Timeout() {
		err = os.ErrDeadlineExceeded
	}
	return n, err
}

func newLabServer(addr string) (*labServer, error) {
	s := &labServer{links: map[string]*link.Session{}, came: map[string]time.Time{}, at: map[string]string{}}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	t := &x509.Certificate{SerialNumber: big.NewInt(1), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, t, t, key.Public(), key)
	if err != nil {
		return nil, err
	}
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	static, err := link.StaticKeyFromPrivate(labKey)
	if err != nil {
		return nil, err
	}
	s.key = static
	in := streams{l, make(chan net.Conn)}
	mux := http.NewServeMux()
	mux.HandleFunc(linkPath, s.serveHost)
	mux.HandleFunc("/peers", s.servePeers)
	mux.HandleFunc(relayPath, func(w http.ResponseWriter, r *http.Request) { s.serveRelay(w, r, in.conns) })
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 30 * time.Second, TLSConfig: &tls.Config{
		MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}},
	}, TLSNextProto: map[string]func(*http.Server, *tls.Conn, http.Handler){}, ErrorLog: slog.NewLogLogger(slog.DiscardHandler, 0)}
	go func() { _ = srv.ServeTLS(l, "", "") }()
	go func() { _ = srv.ServeTLS(in, "", "") }()
	return s, nil
}

// accept is the server's end of a link, nil if there is none.
func (s *labServer) accept(w http.ResponseWriter, r *http.Request) *link.Session {
	peer, err := link.Accept(w, r, link.ServerConfig{Keys: link.StaticKeys(s.key)})
	if err != nil {
		slog.Warn("accept", "path", r.URL.Path, "error", err)
		return nil
	}
	conn, err := peer.Respond(link.Welcome{Status: link.WelcomeOK})
	if err != nil {
		return nil
	}
	sess, err := link.NewServerSession(conn)
	if err != nil {
		return nil
	}
	return sess
}

func (s *labServer) serveHost(w http.ResponseWriter, r *http.Request) {
	sess := s.accept(w, r)
	if sess == nil {
		return
	}
	who := strings.TrimPrefix(r.URL.Path, linkPath)
	s.mu.Lock()
	s.links[who], s.came[who] = sess, time.Now()
	if at := r.URL.Query().Get("at"); at != "" {
		s.at[who] = at
	}
	if s.pulses != nil {
		go s.feel(who, sess)
	}
	s.mu.Unlock()
	_, _, _ = sess.Accept() // hosts open none but the link's own
	s.mu.Lock()
	if s.links[who] == sess {
		delete(s.links, who)
	}
	s.mu.Unlock()
}

func (s *labServer) servePeers(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	l := ways.List{Carry: true}
	for name, at := range s.at {
		l.Hosts = append(l.Hosts, ways.Host{Name: name, Addrs: strings.Split(at, ",")})
	}
	_ = json.NewEncoder(w).Encode(l)
}

func fetchList(ctx context.Context, client *http.Client, server string) (l ways.List, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+server+"/peers", nil)
	if err != nil {
		return l, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return l, err
	}
	defer func() { _ = resp.Body.Close() }()
	return l, json.NewDecoder(resp.Body).Decode(&l)
}

func (s *labServer) serveRelay(w http.ResponseWriter, r *http.Request, conns chan<- net.Conn) {
	sess := s.accept(w, r)
	if sess == nil {
		return
	}
	for {
		raw, err := sess.AcceptRaw()
		if err != nil {
			return
		}
		go func() {
			hdr, st, err := sess.Begin(raw)
			switch {
			case err != nil:
			case link.IsArrivals(hdr):
				link.ServeArrivals(raw)
			default:
				conns <- patient{st}
			}
		}()
	}
}

func (s *labServer) online() []*link.Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*link.Session
	for i := range 1000 {
		if l := s.links[fmt.Sprint(i)]; l != nil {
			out = append(out, l)
		}
	}
	return out
}

func (s *labServer) wait(n int, most time.Duration) error {
	for begin := time.Now(); len(s.online()) < n; time.Sleep(10 * time.Millisecond) {
		if time.Since(begin) > most {
			return fmt.Errorf("%d of %d online after %s", len(s.online()), n, most)
		}
	}
	return nil
}

// phase types on 20 hosts for a while, as bulk others send all they can, and
// returns how long a key took to come back and what the others sent.
func (s *labServer) phase(bulk int, length time.Duration) (keys []time.Duration, mbit float64, failed int) {
	all := s.online()
	ctx, cancel := context.WithTimeout(context.Background(), length)
	defer cancel()
	var mu sync.Mutex
	var wg sync.WaitGroup
	var got int64
	for _, sess := range all[len(all)-bulk:] {
		wg.Go(func() {
			st, err := sess.OpenContext(ctx, v2pb.StreamType_STREAM_TYPE_PROCESS_OPEN, []byte(streamBulk), "")
			if err != nil {
				return
			}
			defer func() { _ = st.Close() }()
			n, _ := io.Copy(io.Discard, st)
			mu.Lock()
			got += n
			mu.Unlock()
		})
	}
	settle := time.Now().Add(length / 4)
	for _, sess := range all[:20] {
		wg.Go(func() {
			ok := typeOn(ctx, sess, func(begin time.Time) {
				if begin.After(settle) {
					mu.Lock()
					keys = append(keys, time.Since(begin))
					mu.Unlock()
				}
			})
			if !ok {
				mu.Lock()
				failed++
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	slices.Sort(keys)
	return keys, float64(got) * 8 / 1e6 / length.Seconds(), failed
}

// typeOn sends a key again and again until ctx ends, and calls back after each
// with when it was sent. It returns false if the host was lost before.
func typeOn(ctx context.Context, sess *link.Session, back func(time.Time)) bool {
	st, err := sess.OpenContext(ctx, v2pb.StreamType_STREAM_TYPE_PROCESS_OPEN, []byte(streamEcho), "")
	if err != nil {
		return true
	}
	defer func() { _ = st.Close() }()
	b := make([]byte, 8)
	for ctx.Err() == nil {
		begin := time.Now()
		if _, err := st.Write(b); err != nil {
			break
		}
		if _, err := io.ReadFull(st, b); err != nil {
			break
		}
		back(begin)
		time.Sleep(100 * time.Millisecond)
	}
	return ctx.Err() != nil
}

// runFleet is the server: it waits for the hosts and prints what it measures.
func runFleet(args []string) error {
	fs := flag.NewFlagSet("fleet", flag.ExitOnError)
	listen := fs.String("listen", ":9555", "")
	n := fs.Int("n", 100, "hosts to wait for")
	length := fs.Duration("phase", 12*time.Second, "length of a phase")
	name := fs.String("name", "", "printed in front")
	lost := fs.Bool("lose-relay", false, "say when to stop the relay, and measure how soon all are back")
	_ = fs.Parse(args)
	s, err := newLabServer(*listen)
	if err != nil {
		return err
	}
	begin := time.Now()
	if err := s.wait(*n, time.Minute); err != nil {
		return err
	}
	fmt.Printf("%s: %d online after %.1f s\n", *name, *n, time.Since(begin).Seconds())
	if *lost {
		return s.afterLoss(*name, *n)
	}
	time.Sleep(time.Second)
	for _, bulk := range []int{0, 1, 10} {
		keys, mbit, failed := s.phase(bulk, *length)
		if len(keys) == 0 {
			return errors.New("no key came back")
		}
		at := func(q float64) int64 { return keys[int(q*float64(len(keys)-1))].Milliseconds() }
		fmt.Printf("%s: %2d hosts sending: a key takes %4d ms, p95 %4d, worst %4d (%d keys); %5.1f Mbit/s; %d terminals lost\n",
			*name, bulk, at(0.5), at(0.95), at(1), len(keys), mbit, failed)
	}
	return nil
}

func (s *labServer) afterLoss(name string, n int) error {
	before := s.online()
	fmt.Println("STOP") // lab.sh stops the relay
	begin := time.Now()
	var took []time.Duration
	for len(took) < n {
		if time.Since(begin) > 2*time.Minute {
			return fmt.Errorf("%d of %d back after %s", len(took), n, time.Since(begin))
		}
		time.Sleep(10 * time.Millisecond)
		took = took[:0]
		s.mu.Lock()
		for who, l := range s.links {
			if !slices.Contains(before, l) {
				took = append(took, s.came[who].Sub(begin))
			}
		}
		s.mu.Unlock()
	}
	slices.Sort(took)
	fmt.Printf("%s: %d back through the other relay, half after %.1f s, all after %.1f s\n", name,
		len(took), took[len(took)/2].Seconds(), took[len(took)-1].Seconds())
	return nil
}

// --- the other kind of relay ---------------------------------------------

// overLink returns a dial function that opens a stream of one link to the
// server for each connection, in place of a connection.
func overLink() dialFunc {
	var mu sync.Mutex
	var sess *link.Session
	return func(ctx context.Context, _, addr string) (net.Conn, error) {
		mu.Lock()
		defer mu.Unlock()
		if sess == nil {
			s, err := dialLab(ctx, addr, relayPath, &http.Client{Transport: &http.Transport{TLSClientConfig: labTLS()}})
			if err != nil {
				return nil, err
			}
			sess = s
			go func() { // it serves the questions about arrivals too
				_, _, _ = s.Accept()
				mu.Lock()
				sess = nil
				mu.Unlock()
			}()
		}
		st, err := sess.Open(v2pb.StreamType_STREAM_TYPE_PROCESS_OPEN, nil, "")
		if err != nil {
			return nil, err
		}
		return streamConn{st}, nil
	}
}

// streamConn is a stream as a connection; the relay sets no deadlines on it.
type streamConn struct{ io.ReadWriteCloser }

func (streamConn) LocalAddr() net.Addr              { return &net.TCPAddr{} }
func (streamConn) RemoteAddr() net.Addr             { return &net.TCPAddr{} }
func (streamConn) SetDeadline(time.Time) error      { return nil }
func (streamConn) SetReadDeadline(time.Time) error  { return nil }
func (streamConn) SetWriteDeadline(time.Time) error { return nil }

package link

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/curve25519"
)

// tapConn records everything written through it and can corrupt or
// duplicate writes on demand, standing in for a hostile proxy.
type tapConn struct {
	net.Conn
	mu      sync.Mutex
	writes  [][]byte
	tamper  bool
	dupNext bool
}

func (c *tapConn) Write(p []byte) (int, error) {
	c.mu.Lock()
	buf := append([]byte(nil), p...)
	c.writes = append(c.writes, append([]byte(nil), p...))
	if c.tamper {
		buf[len(buf)-1] ^= 0x01
	}
	dup := c.dupNext
	c.dupNext = false
	c.mu.Unlock()
	if _, err := c.Conn.Write(buf); err != nil {
		return 0, err
	}
	if dup {
		if _, err := c.Conn.Write(buf); err != nil {
			return 0, err
		}
	}
	return len(p), nil
}

func (c *tapConn) recorded() [][]byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([][]byte(nil), c.writes...)
}

type serverOutcome struct {
	peer *Peer
	conn net.Conn
	err  error
}

// handshakePair runs both sides of the link handshake over net.Pipe.
// The server answers welcome; its outcome arrives on the channel.
func handshakePair(t *testing.T, tl *testLink, cfg ServerConfig, ccfg ClientHandshakeConfig, welcome Welcome) (*tapConn, net.Conn, *Welcome, <-chan serverOutcome, error) {
	t.Helper()
	cRaw, sRaw := net.Pipe()
	t.Cleanup(func() { _ = cRaw.Close(); _ = sRaw.Close() })
	out := make(chan serverOutcome, 1)
	go func() {
		peer, err := ServerHandshake(sRaw, cfg)
		if err != nil {
			out <- serverOutcome{err: err}
			return
		}
		conn, err := peer.Respond(welcome)
		out <- serverOutcome{peer: peer, conn: conn, err: err}
	}()
	tap := &tapConn{Conn: cRaw}
	conn, w, err := ClientHandshake(tap, ccfg)
	return tap, conn, w, out, err
}

func (l *testLink) clientConfig() ClientHandshakeConfig {
	return ClientHandshakeConfig{
		ServerKey: l.server.Public,
		Host:      "platypus.example:443",
		Static:    l.agent,
		Hello:     Hello{Cert: []byte("cert-der")},
	}
}

func TestHandshake_SuccessCarriesIdentityAndData(t *testing.T) {
	tl := newTestLink(t)
	welcome := Welcome{Status: WelcomeOK, ServerKeys: []string{EncodeServerKey(tl.server.Public)}}
	_, conn, w, out, err := handshakePair(t, tl, tl.serverConfig(), tl.clientConfig(), welcome)
	if err != nil {
		t.Fatalf("ClientHandshake: %v", err)
	}
	if len(w.ServerKeys) != 1 || w.ServerKeys[0] != welcome.ServerKeys[0] {
		t.Fatalf("welcome = %+v", w)
	}
	srv := <-out
	if srv.err != nil {
		t.Fatalf("server: %v", srv.err)
	}
	if !bytes.Equal(srv.peer.Static, tl.agent.Public) {
		t.Fatal("server saw a different agent static key")
	}
	if string(srv.peer.Hello.Cert) != "cert-der" || srv.peer.Host != "platypus.example" {
		t.Fatalf("peer = %+v", srv.peer)
	}

	// A write larger than one Noise message crosses intact.
	big := make([]byte, 3*maxPlaintext+17)
	_, _ = rand.Read(big)
	go func() { _, _ = conn.Write(big) }()
	got := make([]byte, len(big))
	if _, err := io.ReadFull(srv.conn, got); err != nil {
		t.Fatalf("read: %v", err)
	}
	if !bytes.Equal(got, big) {
		t.Fatal("payload corrupted in transit")
	}
}

func TestHandshake_WrongServerKeyRejected(t *testing.T) {
	tl := newTestLink(t)
	other, _ := GenerateStaticKey()

	// The agent pins a key the server does not hold.
	ccfg := tl.clientConfig()
	ccfg.ServerKey = other.Public
	_, _, _, out, err := handshakePair(t, tl, tl.serverConfig(), ccfg, Welcome{Status: WelcomeOK})
	if err == nil {
		t.Fatal("client handshake succeeded against an unpinned server key")
	}
	if srv := <-out; !errors.Is(srv.err, ErrUnknownServerKey) {
		t.Fatalf("server err = %v, want ErrUnknownServerKey", srv.err)
	}
}

func TestHandshake_ImpostorServerRejected(t *testing.T) {
	tl := newTestLink(t)
	impostor, _ := GenerateStaticKey()
	// The impostor answers for the pinned key id but holds another
	// private key: the agent must notice at message 2.
	cfg := ServerConfig{Keys: func(KeyID) (StaticKey, error) { return impostor, nil }}
	_, _, _, out, err := handshakePair(t, tl, cfg, tl.clientConfig(), Welcome{Status: WelcomeOK})
	if err == nil {
		t.Fatal("client completed a handshake with an impostor")
	}
	if srv := <-out; !errors.Is(srv.err, ErrHandshake) {
		t.Fatalf("impostor server err = %v, want ErrHandshake", srv.err)
	}
}

func TestHandshake_HostBinding(t *testing.T) {
	tl := newTestLink(t)
	cfg := tl.serverConfig()
	cfg.AllowHost = func(h string) bool { return h == "platypus.example" }

	ccfg := tl.clientConfig()
	ccfg.Host = "other.example"
	_, _, _, out, err := handshakePair(t, tl, cfg, ccfg, Welcome{Status: WelcomeOK})
	if err == nil {
		t.Fatal("handshake succeeded for a disallowed host")
	}
	if srv := <-out; !errors.Is(srv.err, ErrHostNotAllowed) {
		t.Fatalf("server err = %v, want ErrHostNotAllowed", srv.err)
	}
}

func TestHandshake_TamperedPreambleHostRejected(t *testing.T) {
	tl := newTestLink(t)
	cRaw, sRaw := net.Pipe()
	defer cRaw.Close()
	out := make(chan error, 1)
	go func() {
		_, err := ServerHandshake(sRaw, tl.serverConfig())
		out <- err
	}()
	// Client binds "a.example" into the prologue but a proxy rewrites
	// the cleartext host to "b.example".
	go func() { _, _, _ = ClientHandshake(&hostRewriter{Conn: cRaw}, tl.clientConfig()) }()
	if err := <-out; !errors.Is(err, ErrHandshake) {
		t.Fatalf("server err = %v, want ErrHandshake", err)
	}
}

// hostRewriter flips one byte of the hostname in the first frame.
type hostRewriter struct {
	net.Conn
	done bool
}

func (h *hostRewriter) Write(p []byte) (int, error) {
	if !h.done {
		h.done = true
		buf := append([]byte(nil), p...)
		buf[2+1+KeyIDLen+1] ^= 0x01 // first host character
		if _, err := h.Conn.Write(buf); err != nil {
			return 0, err
		}
		return len(p), nil
	}
	return h.Conn.Write(p)
}

func TestHandshake_ReplayRejected(t *testing.T) {
	tl := newTestLink(t)
	tap, conn, _, out, err := handshakePair(t, tl, tl.serverConfig(), tl.clientConfig(), Welcome{Status: WelcomeOK})
	if err != nil {
		t.Fatalf("ClientHandshake: %v", err)
	}
	_ = conn.Close()
	<-out
	rec := tap.recorded()
	if len(rec) < 2 {
		t.Fatalf("recorded %d writes, want at least 2", len(rec))
	}

	// Replay the agent's two handshake messages to a fresh server.
	cRaw, sRaw := net.Pipe()
	defer cRaw.Close()
	res := make(chan error, 1)
	go func() {
		_, err := ServerHandshake(sRaw, tl.serverConfig())
		res <- err
	}()
	_ = cRaw.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := cRaw.Write(rec[0]); err != nil {
		t.Fatalf("replay msg1: %v", err)
	}
	if _, err := readMsg(cRaw); err != nil { // fresh msg2
		t.Fatalf("read msg2: %v", err)
	}
	if _, err := cRaw.Write(rec[1]); err != nil {
		t.Fatalf("replay msg3: %v", err)
	}
	if err := <-res; !errors.Is(err, ErrHandshake) {
		t.Fatalf("replayed handshake: err = %v, want ErrHandshake", err)
	}
}

func TestSecureConn_TamperedFrameRejected(t *testing.T) {
	tl := newTestLink(t)
	tap, conn, _, out, err := handshakePair(t, tl, tl.serverConfig(), tl.clientConfig(), Welcome{Status: WelcomeOK})
	if err != nil {
		t.Fatalf("ClientHandshake: %v", err)
	}
	srv := <-out
	tap.mu.Lock()
	tap.tamper = true
	tap.mu.Unlock()
	go func() { _, _ = conn.Write([]byte("hello")) }()
	buf := make([]byte, 16)
	if _, err := srv.conn.Read(buf); !errors.Is(err, ErrTampered) {
		t.Fatalf("read err = %v, want ErrTampered", err)
	}
	// The failure is sticky: the stream is dead.
	if _, err := srv.conn.Read(buf); err == nil {
		t.Fatal("read after tamper succeeded")
	}
}

func TestSecureConn_ReplayedFrameRejected(t *testing.T) {
	tl := newTestLink(t)
	tap, conn, _, out, err := handshakePair(t, tl, tl.serverConfig(), tl.clientConfig(), Welcome{Status: WelcomeOK})
	if err != nil {
		t.Fatalf("ClientHandshake: %v", err)
	}
	srv := <-out
	tap.mu.Lock()
	tap.dupNext = true
	tap.mu.Unlock()
	go func() { _, _ = conn.Write([]byte("once")) }()
	buf := make([]byte, 4)
	if _, err := io.ReadFull(srv.conn, buf); err != nil || string(buf) != "once" {
		t.Fatalf("first read = %q, %v", buf, err)
	}
	if _, err := srv.conn.Read(buf); !errors.Is(err, ErrTampered) {
		t.Fatalf("duplicate frame: err = %v, want ErrTampered", err)
	}
}

func TestHandshake_WelcomeStatusesClassified(t *testing.T) {
	cases := []struct {
		status string
		want   error
	}{
		{WelcomePending, ErrPendingApproval},
		{WelcomeRejected, ErrApprovalRejected},
		{WelcomeDenied, ErrLinkDenied},
	}
	for _, tc := range cases {
		t.Run(tc.status, func(t *testing.T) {
			tl := newTestLink(t)
			_, _, _, out, err := handshakePair(t, tl, tl.serverConfig(), tl.clientConfig(), Welcome{Status: tc.status, Message: "nope"})
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if srv := <-out; srv.err != nil || srv.conn != nil {
				t.Fatalf("server outcome = %+v", srv)
			}
		})
	}
}

func TestEnrollSeal_RoundTrip(t *testing.T) {
	tl := newTestLink(t)
	body, opener, err := SealEnrollRequest(tl.server.Public, "platypus.example", []byte("pat-and-csr"))
	if err != nil {
		t.Fatalf("SealEnrollRequest: %v", err)
	}
	if bytes.Contains(body, []byte("pat-and-csr")) {
		t.Fatal("request body carries the payload in clear")
	}
	payload, sealer, err := OpenEnrollRequest(body, tl.serverConfig())
	if err != nil {
		t.Fatalf("OpenEnrollRequest: %v", err)
	}
	if string(payload) != "pat-and-csr" || sealer.Host != "platypus.example" {
		t.Fatalf("payload=%q host=%q", payload, sealer.Host)
	}
	resp, err := sealer.Seal([]byte("cert"))
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	got, err := opener.Open(resp)
	if err != nil || string(got) != "cert" {
		t.Fatalf("Open = %q, %v", got, err)
	}
}

func TestEnrollSeal_ForgedResponseRejected(t *testing.T) {
	tl := newTestLink(t)
	body, opener, err := SealEnrollRequest(tl.server.Public, "platypus.example", []byte("x"))
	if err != nil {
		t.Fatal(err)
	}
	// An impostor that cannot decrypt the request answers with its
	// own key under the same key id.
	impostor, _ := GenerateStaticKey()
	cfg := ServerConfig{Keys: func(KeyID) (StaticKey, error) { return impostor, nil }}
	if _, _, err := OpenEnrollRequest(body, cfg); !errors.Is(err, ErrHandshake) {
		t.Fatalf("impostor opened request: %v", err)
	}
	// And a response sealed for a different request does not open.
	body2, _, _ := SealEnrollRequest(tl.server.Public, "platypus.example", []byte("y"))
	_, sealer2, err := OpenEnrollRequest(body2, tl.serverConfig())
	if err != nil {
		t.Fatal(err)
	}
	resp2, _ := sealer2.Seal([]byte("cert"))
	if _, err := opener.Open(resp2); !errors.Is(err, ErrHandshake) {
		t.Fatalf("foreign response opened: %v", err)
	}
}

func TestEnrollSeal_PurposeSeparation(t *testing.T) {
	tl := newTestLink(t)
	body, _, err := SealEnrollRequest(tl.server.Public, "platypus.example", nil)
	if err != nil {
		t.Fatal(err)
	}
	// An enrollment message fed to the link responder fails: the
	// purpose is bound into the prologue.
	cRaw, sRaw := net.Pipe()
	defer cRaw.Close()
	res := make(chan error, 1)
	go func() {
		_, err := ServerHandshake(sRaw, tl.serverConfig())
		res <- err
	}()
	go func() { _ = writeMsg(cRaw, body) }()
	if err := <-res; !errors.Is(err, ErrHandshake) {
		t.Fatalf("err = %v, want ErrHandshake", err)
	}
}

func TestStaticKeyFromEd25519_MatchesCertificateKey(t *testing.T) {
	for range 8 {
		pub, priv, _ := ed25519.GenerateKey(rand.Reader)
		sk, err := StaticKeyFromEd25519(priv)
		if err != nil {
			t.Fatal(err)
		}
		fromPub, err := X25519FromEd25519Public(pub)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(sk.Public, fromPub) {
			t.Fatal("public halves of the Ed25519 → X25519 map disagree")
		}
		want, _ := curve25519.X25519(sk.Private, curve25519.Basepoint)
		if !bytes.Equal(want, sk.Public) {
			t.Fatal("static key public half does not match its private half")
		}
	}
}

func TestServerKeyEncoding(t *testing.T) {
	k, _ := GenerateStaticKey()
	enc := EncodeServerKey(k.Public)
	got, err := ParseServerKey(enc)
	if err != nil || !bytes.Equal(got, k.Public) {
		t.Fatalf("round trip: %v", err)
	}
	if _, err := ParseServerKey("short"); err == nil {
		t.Fatal("short key accepted")
	}
}

func TestNormalizeHost(t *testing.T) {
	for in, want := range map[string]string{
		"Platypus.Example:443": "platypus.example",
		"[::1]:8443":           "::1",
		"host.example.":        "host.example",
		"10.0.0.1":             "10.0.0.1",
	} {
		if got := NormalizeHost(in); got != want {
			t.Errorf("NormalizeHost(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCheckEndpoint(t *testing.T) {
	for in, ok := range map[string]bool{
		"srv.example.com:443": true, "10.0.0.1:1": true, "[::1]:65535": true,
		"[fe80::1%eth0]:443": true,
		"srv.example.com":    false, "srv.example.com:": false, ":443": false, "::1": false,
		"srv.example.com:0": false, "srv.example.com:65536": false, "srv.example.com:-1": false,
		"srv.example.com:+443": false, "srv.example.com:https": false, "srv.example.com:443 ": false,
		"srv.example.com:443'; x; '": false, "srv.example.com:443\u2019; x; \u2018": false,
		"srv.example.com:$(x)": false, "srv.example.com:443\n": false, "srv.example.com:\u0664\u0664\u0663": false,
		// A dangerous character in the HOST half, which goes into the commands.
		`a"b:443`: false, "a b:443": false, "a$b:443": false, "a`b:443": false, "a/b:443": false,
		// "%" belongs only to an IPv6 zone, once, with a zone after it.
		"example.com%eth0:443": false, "[fe80::1%]:443": false, "[fe80::1%a%b]:443": false,
		"host%2fx:443": false, "[fe80::1%zone1]:443": true,
	} {
		if err := CheckEndpoint(in); (err == nil) != ok {
			t.Errorf("CheckEndpoint(%q) = %v, want ok %v", in, err, ok)
		}
	}
}

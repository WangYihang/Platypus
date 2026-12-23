package link

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"github.com/flynn/noise"
	"github.com/hashicorp/yamux"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// budgetPair is a link whose handshake ran, so both sides have a budget.
func budgetPair(t *testing.T) (server, agent *Session, atAgent chan net.Conn) {
	t.Helper()
	atAgent = make(chan net.Conn, 100)
	tl := newTestLink(t)
	near, far := tcpPair(t)
	ready := make(chan *Session, 1)
	go func() {
		defer close(ready)
		peer, err := ServerHandshake(near, tl.serverConfig())
		if err != nil {
			return
		}
		conn, err := peer.Respond(Welcome{Status: WelcomeOK})
		if err != nil {
			return
		}
		if s, err := NewServerSession(conn); err == nil {
			ready <- s
		}
	}()
	conn, _, err := ClientHandshake(far, tl.clientConfig())
	if err != nil {
		t.Fatal(err)
	}
	if agent, err = NewClientSession(conn); err != nil {
		t.Fatal(err)
	}
	if server = <-ready; server == nil {
		t.Fatal("no server session")
	}
	t.Cleanup(func() { _ = agent.Close(); _ = server.Close() })
	go func() { _, _, _ = server.Accept() }() // answers about arrivals
	go func() {
		for {
			_, st, err := agent.Accept()
			if err != nil {
				return
			}
			atAgent <- st.(net.Conn)
		}
	}()
	return server, agent, atAgent
}

func tcpPair(t *testing.T) (near, far net.Conn) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	if far, err = net.Dial("tcp", ln.Addr().String()); err != nil {
		t.Fatal(err)
	}
	if near, err = ln.Accept(); err != nil {
		t.Fatal(err)
	}
	return near, far
}

// openBoth is a stream from server to agent, both ends.
func openBoth(t *testing.T, server *Session, atAgent chan net.Conn) (net.Conn, net.Conn) {
	t.Helper()
	st, err := server.Open(v2pb.StreamType_STREAM_TYPE_FILE_WRITE, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	return st.(*boundStream).ReadWriteCloser.(net.Conn), <-atAgent
}

// settled waits until nothing is under way any more.
func settled(t *testing.T, b *budget) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		b.mu.Lock()
		used, waiting := b.used, len(b.waiting)
		b.mu.Unlock()
		if used == 0 && waiting == 0 {
			return
		}
		if time.Now().After(end) {
			t.Fatalf("%d bytes are never given back, %d wait", used, waiting)
		}
	}
}

func TestBudgetStream_ContentAndAccounts(t *testing.T) {
	server, agent, atAgent := budgetPair(t)
	data := bytes.Repeat([]byte("0123456789abcde"), 1<<20)
	for _, dir := range []struct {
		name string
		b    *budget
		back bool
	}{{"to the agent", server.arrivals.budget, false}, {"to the server", agent.arrivals.budget, true}} {
		from, to := openBoth(t, server, atAgent)
		if dir.back {
			from, to = to, from
		}
		go func() {
			for p := data; len(p) > 0; { // chunks of odd sizes, small ones too
				n := min(len(p), 1+len(p)%300_000)
				if _, err := from.Write(p[:n]); err != nil {
					break
				}
				p = p[n:]
			}
			_ = from.Close()
		}()
		h := sha256.New()
		n, err := io.Copy(h, to)
		if err != nil || int(n) != len(data) || [32]byte(h.Sum(nil)) != sha256.Sum256(data) {
			t.Errorf("%s: %d of %d bytes, %v, or other content", dir.name, n, len(data), err)
		}
		settled(t, dir.b)
	}
}

// A reader that does not read holds up its own stream, no other.
func TestBudgetStream_SlowReaders(t *testing.T) {
	server, _, atAgent := budgetPair(t)
	for range 20 {
		slow, _ := openBoth(t, server, atAgent)
		go func() { _, _ = slow.Write(make([]byte, 2*sharedWindow)) }()
	}
	settled(t, server.arrivals.budget) // though all of them are stuck
	from, to := openBoth(t, server, atAgent)
	const size = 20 << 20
	go func() { _, _ = from.Write(make([]byte, size)) }()
	done := make(chan error, 1)
	go func() { _, err := io.CopyN(io.Discard, to, size); done <- err }()
	select {
	case err := <-done:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(10 * time.Second):
		t.Error("slow readers hold up another stream")
	}
}

// Once the reader goes on, so does the stuck write, and nothing is lost.
func TestBudgetStream_ReaderPauses(t *testing.T) {
	server, _, atAgent := budgetPair(t)
	from, to := openBoth(t, server, atAgent)
	data := bytes.Repeat([]byte("abcdefg"), sharedWindow)
	wrote := make(chan error, 1)
	go func() { _, err := from.Write(data); wrote <- err }()
	settled(t, server.arrivals.budget)
	select {
	case <-wrote:
		t.Fatal("the write did not wait for the reader")
	case <-time.After(100 * time.Millisecond):
	}
	got := make([]byte, len(data))
	if _, err := io.ReadFull(to, got); err != nil || !bytes.Equal(got, data) {
		t.Errorf("other content, %v", err)
	}
	if err := <-wrote; err != nil {
		t.Error(err)
	}
}

// What ends a write that waits: a deadline (operations.endWrite), Close, the
// other side and the end of the link.
func TestBudgetStream_Ends(t *testing.T) {
	for name, end := range map[string]func(from, to net.Conn, server *Session){
		"deadline":     func(from, _ net.Conn, _ *Session) { _ = from.SetWriteDeadline(time.Now()) },
		"both":         func(from, _ net.Conn, _ *Session) { _ = from.SetDeadline(time.Now().Add(50 * time.Millisecond)) },
		"close":        func(from, _ net.Conn, _ *Session) { _ = from.Close() },
		"link is lost": func(_, _ net.Conn, server *Session) { _ = server.Close() },
	} {
		t.Run(name, func(t *testing.T) {
			server, _, atAgent := budgetPair(t)
			from, to := openBoth(t, server, atAgent)
			wrote := make(chan error, 1)
			go func() { _, err := from.Write(make([]byte, 4*sharedWindow)); wrote <- err }()
			settled(t, server.arrivals.budget)
			end(from, to, server)
			select {
			case err := <-wrote:
				if err == nil {
					t.Error("the write reports success")
				}
			case <-time.After(5 * time.Second):
				t.Fatal("the write never ends")
			}
			settled(t, server.arrivals.budget)
		})
	}
}

// A deadline that is set while a piece is on its way counts afterwards.
func TestBudgetStream_DeadlineWhileBusy(t *testing.T) {
	server, _, atAgent := budgetPair(t)
	from, to := openBoth(t, server, atAgent)
	go func() { _, _ = io.Copy(io.Discard, to) }()
	wrote := make(chan error, 1)
	go func() {
		for {
			if _, err := from.Write(make([]byte, 1<<20)); err != nil {
				wrote <- err
				return
			}
		}
	}()
	time.Sleep(50 * time.Millisecond)
	_ = from.SetWriteDeadline(time.Now())
	select {
	case err := <-wrote:
		if !errors.Is(err, yamux.ErrTimeout) {
			t.Error(err)
		}
	case <-time.After(5 * time.Second):
		t.Error("the write never ends")
	}
	_ = from.SetWriteDeadline(time.Time{})
	if _, err := from.Write(make([]byte, 1<<20)); err != nil {
		t.Errorf("after the deadline was removed: %v", err)
	}
}

// The peer never tells of an arrival: transfers stop for as long as this side
// waits, then they go on without the budget. After a while it is tried again.
func TestBudgetStream_NoAnswers(t *testing.T) {
	server, _, atAgent := budgetPair(t)
	a := server.arrivals
	from, to := openBoth(t, server, atAgent)
	opened := 0
	a.open = func() (net.Conn, error) {
		near, far := tcpPair(t)
		opened++
		go func() { time.Sleep(200 * time.Millisecond); _ = far.Close() }() // answerWait is 10 s
		return near, nil
	}
	const size = 50 << 20
	go func() { _, _ = from.Write(make([]byte, size)) }()
	_ = to.SetReadDeadline(time.Now().Add(10 * time.Second))
	if n, err := io.CopyN(io.Discard, to, size); err != nil {
		t.Fatalf("stopped after %d bytes: %v", n, err)
	}
	settled(t, a.budget)
	if opened != 1 {
		t.Errorf("asked on %d streams while the budget is off", opened)
	}
	a.budget.mu.Lock()
	a.budget.off = time.Time{}
	a.budget.mu.Unlock()
	a.open = server.openArrivals
	go func() { _, _ = from.Write(make([]byte, size)) }()
	if n, err := io.CopyN(io.Discard, to, size); err != nil {
		t.Fatalf("the second time: stopped after %d bytes: %v", n, err)
	}
	settled(t, a.budget)
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.stream == nil {
		t.Error("the budget is not used again")
	}
}

// Towards a peer of the previous release, which knows nothing of budgets,
// all is as before: no budget, and no larger window for it to fill.
func TestBudget_OldPeer(t *testing.T) {
	mux := func(conn net.Conn, side func(io.ReadWriteCloser, *yamux.Config) (*yamux.Session, error)) *yamux.Session {
		cfg := yamux.DefaultConfig()
		cfg.LogOutput = io.Discard
		s, err := side(conn, cfg)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	for name, connect := range map[string]func(tl *testLink, near, far net.Conn) (*Session, *yamux.Session){
		"old agent": func(tl *testLink, near, far net.Conn) (*Session, *yamux.Session) {
			ready := make(chan net.Conn, 1)
			go func() {
				defer close(ready)
				if peer, err := ServerHandshake(near, tl.serverConfig()); err == nil {
					conn, _ := peer.Respond(Welcome{Status: WelcomeOK})
					ready <- conn
				}
			}()
			cfg := tl.clientConfig()
			pre, err := newPreamble(cfg.ServerKey, cfg.Host)
			if err != nil {
				t.Fatal(err)
			}
			hs, err := noise.NewHandshakeState(noise.Config{
				CipherSuite: cipherSuite, Random: rand.Reader, Pattern: noise.HandshakeXK, Initiator: true,
				Prologue: prologue(purposeLink, pre.host), StaticKeypair: cfg.Static, PeerStatic: cfg.ServerKey,
			})
			if err != nil {
				t.Fatal(err)
			}
			send, recv, err := runInitiatorXK(far, hs, pre, []byte(`{"cert":"Y2VydA=="}`))
			if err != nil {
				t.Fatal(err)
			}
			old := newSecureConn(far, send, recv)
			if _, err := readWelcome(old); err != nil { // a new field does no harm
				t.Fatal(err)
			}
			s, err := NewServerSession(<-ready)
			if err != nil {
				t.Fatal(err)
			}
			return s, mux(old, yamux.Client)
		},
		"old server": func(tl *testLink, near, far net.Conn) (*Session, *yamux.Session) {
			ready := make(chan net.Conn, 1)
			go func() {
				defer close(ready)
				if peer, err := ServerHandshake(near, tl.serverConfig()); err == nil {
					_ = writeMsg(peer.conn, []byte(`{"status":"ok"}`))
					ready <- peer.conn
				}
			}()
			conn, _, err := ClientHandshake(far, tl.clientConfig())
			if err != nil {
				t.Fatal(err)
			}
			s, err := NewClientSession(conn)
			if err != nil {
				t.Fatal(err)
			}
			return s, mux(<-ready, yamux.Server)
		},
	} {
		t.Run(name, func(t *testing.T) {
			near, far := tcpPair(t)
			s, old := connect(newTestLink(t), near, far)
			defer func() { _ = s.Close(); _ = old.Close() }()
			if s.arrivals != nil {
				t.Error("a budget towards an old peer")
			}
			st, err := s.Open(v2pb.StreamType_STREAM_TYPE_FILE_READ, nil, "")
			if err != nil {
				t.Fatal(err)
			}
			from, err := old.AcceptStream()
			if err != nil {
				t.Fatal(err)
			}
			_ = from.SetWriteDeadline(time.Now().Add(300 * time.Millisecond))
			if n, _ := from.Write(make([]byte, sharedWindow)); n != 256<<10 {
				t.Errorf("the old peer could send %d bytes ahead", n)
			}
			if n, err := io.CopyN(io.Discard, st, 256<<10); err != nil {
				t.Errorf("%d bytes arrived: %v", n, err)
			}
		})
	}
}

package cluster

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"

	"github.com/hashicorp/yamux"

	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/metrics"
)

// The channel between replicas: one TCP connection for each pair, dialled on
// first use, with the Noise handshake of link.ReplicaClientHandshake and then
// yamux. Every stream is one forwarded agent stream or HTTP request: a request
// frame, a response frame (u32 length and JSON), then raw bytes.
//
// The hellos agree on the highest common protocol version, so that a rolling
// upgrade works: add fields, never reuse one; an unknown op is refused
// with unsupported_op.

// Protocol versions this build speaks.
const (
	ProtoVersion    = 1
	MinProtoVersion = 1
)

// Channel ops.
const (
	opAgentStream = "agent.stream"
	opHTTP        = "http"
	opPing        = "ping"
)

// Response codes.
const (
	codeNotHere     = "not_here"
	codeOpenFailed  = "open_failed"
	codeUnsupported = "unsupported_op"
)

// ErrNotHere is returned when the replica asked to open an agent
// stream no longer holds that agent's link (it moved or dropped).
var ErrNotHere = errors.New("cluster: agent not connected to that replica")

const maxFrame = 64 << 10

type hello struct {
	ReplicaID string `json:"replica_id"`
	BootID    string `json:"boot_id,omitempty"`
	Version   string `json:"version,omitempty"`
	Min       int    `json:"min"`
	Max       int    `json:"max"`
	// Proto is set by the responder: the version the connection uses.
	Proto int `json:"proto,omitempty"`
}

type request struct {
	Proto   int    `json:"v"`
	Op      string `json:"op"`
	Origin  string `json:"origin,omitempty"`
	AgentID string `json:"agent_id,omitempty"`
	// Endless and Continuing are link.EndlessStream and link.ContinuingStream.
	Endless    bool `json:"endless,omitempty"`
	Continuing bool `json:"continuing,omitempty"`
}

type response struct {
	OK            bool   `json:"ok"`
	Code          string `json:"code,omitempty"`
	Error         string `json:"error,omitempty"`
	LinkSessionID string `json:"link_session_id,omitempty"`
	// Preparing is link.Session.Preparing of the agent.
	Preparing bool `json:"preparing,omitempty"`
}

func writeFrame(w io.Writer, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	buf := make([]byte, 4+len(b))
	binary.BigEndian.PutUint32(buf, uint32(len(b)))
	copy(buf[4:], b)
	_, err = w.Write(buf)
	return err
}

func readFrame(r io.Reader, v any) error {
	var hdr [4]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return err
	}
	n := binary.BigEndian.Uint32(hdr[:])
	if n > maxFrame {
		return fmt.Errorf("cluster: frame of %d bytes", n)
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(r, b); err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// negotiate picks the protocol version for a peer's range.
func negotiate(peer hello) (int, error) {
	v := min(ProtoVersion, peer.Max)
	if v < max(MinProtoVersion, peer.Min) {
		return 0, fmt.Errorf("cluster: no common protocol version (ours %d-%d, peer %d-%d)",
			MinProtoVersion, ProtoVersion, peer.Min, peer.Max)
	}
	return v, nil
}

func yamuxConfig() *yamux.Config {
	cfg := yamux.DefaultConfig()
	cfg.LogOutput = io.Discard
	return cfg
}

// ---- server side ----------------------------------------------------

// serve accepts replica connections until ln closes.
func (n *Node) serve(ln net.Listener) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		go n.serveConn(conn)
	}
}

func (n *Node) serveConn(raw net.Conn) {
	_ = raw.SetDeadline(time.Now().Add(10 * time.Second))
	var peer hello
	conn, _, err := link.ReplicaServerHandshake(raw, n.psk, func(b []byte) ([]byte, error) {
		if err := json.Unmarshal(b, &peer); err != nil {
			return nil, err
		}
		v, err := negotiate(peer)
		if err != nil {
			return nil, err
		}
		return json.Marshal(hello{ReplicaID: n.cfg.ReplicaID, BootID: n.bootID, Version: n.cfg.Version,
			Min: MinProtoVersion, Max: ProtoVersion, Proto: v})
	})
	if err != nil {
		n.logger.Warn("cluster: refused replica connection", "remote", raw.RemoteAddr().String(), "error", err.Error())
		_ = raw.Close()
		return
	}
	_ = raw.SetDeadline(time.Time{})
	sess, err := link.NewMux(conn, yamuxConfig(), yamux.Server)
	if err != nil {
		_ = conn.Close()
		return
	}
	n.trackConn(sess)
	defer n.untrackConn(sess)
	for {
		st, err := sess.AcceptStream()
		if err != nil {
			return
		}
		go n.serveStream(st)
	}
}

func (n *Node) serveStream(st net.Conn) {
	_ = st.SetDeadline(time.Now().Add(10 * time.Second))
	var req request
	if err := readFrame(st, &req); err != nil {
		_ = st.Close()
		return
	}
	_ = st.SetDeadline(time.Time{})
	switch req.Op {
	case opAgentStream:
		n.serveAgentStream(st, req)
	case opHTTP:
		n.serveHTTP(st)
	case opPing:
		_ = writeFrame(st, response{OK: true})
		_ = st.Close()
	default:
		_ = writeFrame(st, response{Code: codeUnsupported, Error: "unsupported op " + req.Op})
		_ = st.Close()
	}
}

func (n *Node) serveAgentStream(st net.Conn, req request) {
	sess, lsid, ok := n.links.GetLocal(req.AgentID)
	if !ok || sess.Moving() && !req.Continuing {
		metrics.ClusterForward("in", "agent_stream", codeNotHere)
		_ = writeFrame(st, response{Code: codeNotHere, Error: ErrNotHere.Error()})
		_ = st.Close()
		return
	}
	ctx := context.Background()
	if req.Continuing {
		ctx = link.ContinuingStream(ctx)
	}
	agent, err := sess.OpenRaw(ctx)
	if errors.Is(err, link.ErrLinkMoving) {
		metrics.ClusterForward("in", "agent_stream", codeNotHere)
		_ = writeFrame(st, response{Code: codeNotHere, Error: ErrNotHere.Error()})
		_ = st.Close()
		return
	}
	if err != nil {
		metrics.ClusterForward("in", "agent_stream", "error")
		_ = writeFrame(st, response{Code: codeOpenFailed, Error: err.Error()})
		_ = st.Close()
		return
	}
	if err := writeFrame(st, response{OK: true, LinkSessionID: lsid, Preparing: sess.Preparing()}); err != nil {
		_ = agent.Close()
		_ = st.Close()
		return
	}
	metrics.ClusterForward("in", "agent_stream", "ok")
	done := make(chan struct{})
	defer close(done)
	if req.Endless {
		go func() {
			select {
			case <-sess.MoveBegun():
				link.EndStream(agent)
				link.EndStream(st)
			case <-done:
			}
		}()
	}
	pipe(st, agent)
}

// pipe copies both ways, half-closing each side when its source ends,
// so the protocol on top sees the same EOFs it would see locally.
func pipe(a, b io.ReadWriteCloser) {
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); _, _ = io.Copy(b, a); _ = b.Close() }()
	go func() { defer wg.Done(); _, _ = io.Copy(a, b); _ = a.Close() }()
	wg.Wait()
}

func (n *Node) serveHTTP(st net.Conn) {
	if n.httpLn == nil {
		_ = writeFrame(st, response{Code: codeUnsupported, Error: "no http handler"})
		_ = st.Close()
		return
	}
	if err := writeFrame(st, response{OK: true}); err != nil {
		_ = st.Close()
		return
	}
	metrics.ClusterForward("in", "http", "ok")
	if !n.httpLn.push(st) {
		_ = st.Close()
	}
}

// ---- client side ----------------------------------------------------

// peerConn is the client side of a connection to one replica.
type peerConn struct {
	sess  *link.Mux
	proto int
}

// pool keeps one connection per peer address.
type pool struct {
	n     *Node
	mu    sync.Mutex
	peers map[string]*peerConn
	dial  sync.Map // addr -> *sync.Mutex, one dial at a time per peer
}

func newPool(n *Node) *pool { return &pool{n: n, peers: map[string]*peerConn{}} }

func (p *pool) get(ctx context.Context, addr string) (*peerConn, error) {
	p.mu.Lock()
	pc := p.peers[addr]
	p.mu.Unlock()
	if pc != nil && !pc.sess.IsClosed() {
		return pc, nil
	}
	lk, _ := p.dial.LoadOrStore(addr, &sync.Mutex{})
	mu := lk.(*sync.Mutex)
	mu.Lock()
	defer mu.Unlock()
	p.mu.Lock()
	pc = p.peers[addr]
	p.mu.Unlock()
	if pc != nil && !pc.sess.IsClosed() {
		return pc, nil
	}
	pc, err := p.connect(ctx, addr)
	if err != nil {
		return nil, err
	}
	p.mu.Lock()
	p.peers[addr] = pc
	p.mu.Unlock()
	return pc, nil
}

func (p *pool) connect(ctx context.Context, addr string) (*peerConn, error) {
	dctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var d net.Dialer
	raw, err := d.DialContext(dctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("cluster: dial replica %s: %w", addr, err)
	}
	if dl, ok := dctx.Deadline(); ok {
		_ = raw.SetDeadline(dl)
	}
	me, _ := json.Marshal(hello{ReplicaID: p.n.cfg.ReplicaID, BootID: p.n.bootID, Version: p.n.cfg.Version,
		Min: MinProtoVersion, Max: ProtoVersion})
	conn, reply, err := link.ReplicaClientHandshake(raw, p.n.psk, me)
	if err != nil {
		_ = raw.Close()
		return nil, fmt.Errorf("cluster: replica %s: %w", addr, err)
	}
	_ = raw.SetDeadline(time.Time{})
	var peer hello
	if err := json.Unmarshal(reply, &peer); err != nil || peer.Proto < MinProtoVersion || peer.Proto > ProtoVersion {
		_ = conn.Close()
		return nil, fmt.Errorf("cluster: replica %s answered an unusable protocol version", addr)
	}
	sess, err := link.NewMux(conn, yamuxConfig(), yamux.Client)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	p.n.trackConn(sess)
	go func() { <-sess.CloseChan(); p.n.untrackConn(sess) }()
	return &peerConn{sess: sess, proto: peer.Proto}, nil
}

func (p *pool) closeAll() {
	p.mu.Lock()
	peers := p.peers
	p.peers = map[string]*peerConn{}
	p.mu.Unlock()
	for _, pc := range peers {
		_ = pc.sess.Close()
	}
}

// open opens a stream to addr for op and returns it once the peer
// accepted the request.
func (p *pool) open(ctx context.Context, addr string, req request) (net.Conn, response, error) {
	pc, err := p.get(ctx, addr)
	if err != nil {
		return nil, response{}, err
	}
	st, err := pc.sess.OpenStream()
	if err != nil {
		return nil, response{}, fmt.Errorf("cluster: open stream to %s: %w", addr, err)
	}
	dl := time.Now().Add(10 * time.Second)
	if d, ok := ctx.Deadline(); ok && d.Before(dl) {
		dl = d
	}
	_ = st.SetDeadline(dl)
	req.Proto = pc.proto
	req.Origin = p.n.cfg.ReplicaID
	var resp response
	if err := writeFrame(st, req); err == nil {
		err = readFrame(st, &resp)
		if err != nil {
			_ = st.Close()
			return nil, response{}, fmt.Errorf("cluster: replica %s: %w", addr, err)
		}
	} else {
		_ = st.Close()
		return nil, response{}, err
	}
	_ = st.SetDeadline(time.Time{})
	if !resp.OK {
		_ = st.Close()
		if resp.Code == codeNotHere {
			return nil, resp, ErrNotHere
		}
		return nil, resp, fmt.Errorf("cluster: replica %s: %s (%s)", addr, resp.Error, resp.Code)
	}
	return st, resp, nil
}

// Ping checks the channel to addr end to end.
func (n *Node) Ping(ctx context.Context, addr string) error {
	st, _, err := n.pool.open(ctx, addr, request{Op: opPing})
	if err == nil {
		_ = st.Close()
	}
	return err
}

// chanListener is a net.Listener fed with forwarded HTTP streams.
type chanListener struct {
	ch     chan net.Conn
	done   chan struct{}
	closed sync.Once
}

func newChanListener() *chanListener {
	return &chanListener{ch: make(chan net.Conn), done: make(chan struct{})}
}

func (l *chanListener) push(c net.Conn) bool {
	select {
	case l.ch <- c:
		return true
	case <-l.done:
		return false
	}
}

func (l *chanListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.ch:
		return c, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}

func (l *chanListener) Close() error {
	l.closed.Do(func() { close(l.done) })
	return nil
}

func (l *chanListener) Addr() net.Addr { return replicaAddr{} }

type replicaAddr struct{}

func (replicaAddr) Network() string { return "replica" }
func (replicaAddr) String() string  { return "replica-channel" }

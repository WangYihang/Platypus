package link

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/hashicorp/yamux"
	"google.golang.org/protobuf/proto"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Session is the v2 link session: a hashicorp/yamux multiplexer
// plus helpers that pair every new stream with a StreamHeader
// handshake. Both sides of the connection wrap the same underlying
// net.Conn in a Session; the yamux protocol is symmetric aside
// from the initial role negotiation.
//
// linkSessionID is a logging-only identifier. The server stamps it
// after Register so every StreamHeader emitted on this session can
// carry the same id without callers threading it through. Empty on
// the agent side until / unless we wire a Hello frame to push it
// down — empty stays a valid value (just renders as an empty field
// in the agent log line).
type Session struct {
	sess *yamux.Session
	// client marks a Session made by Dial: closing it reports
	// StateDisconnected to the client observer.
	client bool

	mu            sync.RWMutex
	linkSessionID string

	// opener, when set, makes this a remote session (#425): the agent's
	// link is held by another server replica and every stream is
	// opened through the replica-to-replica channel instead of a local
	// yamux session. sess is nil then.
	opener StreamOpener

	// Drain hand-over (#438) on a local session: active counts the
	// streams this side opened that are not closed yet; once moving is
	// set new ones are refused with ErrLinkMoving.
	active atomic.Int64
	moving atomic.Bool

	// arrivals, unless nil, keeps the budget of what the streams may send at
	// once. Both sides have one or neither: see Hello.Budget.
	arrivals *arrivals

	// counted counts the bytes of a local session, see Traffic.
	counted *countedConn
}

// ErrLinkMoving is returned when opening a stream on a link the server
// is handing over (draining): the agent is about to reconnect, to
// another replica in a cluster.
var ErrLinkMoving = errors.New("link: agent link is moving to another server")

// BeginMove refuses new streams on this session (ErrLinkMoving); the
// open ones carry on. See WaitIdle.
func (s *Session) BeginMove() { s.moving.Store(true) }

// Moving reports whether BeginMove was called.
func (s *Session) Moving() bool { return s.moving.Load() }

// WaitIdle returns once every stream this side opened is closed, or ctx
// ends (it then returns ctx's error). Call after BeginMove, so the
// count can only go down.
func (s *Session) WaitIdle(ctx context.Context) error {
	t := time.NewTicker(20 * time.Millisecond)
	defer t.Stop()
	for s.active.Load() > 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
	return nil
}

// openTracked opens a yamux stream counted in active, unless the
// session is moving. The count goes up before the moving check, so a
// WaitIdle that started after BeginMove never misses it.
func (s *Session) openTracked() (net.Conn, error) {
	s.active.Add(1)
	if s.moving.Load() {
		s.active.Add(-1)
		return nil, ErrLinkMoving
	}
	st, err := s.sess.OpenStream()
	if err != nil {
		s.active.Add(-1)
		return nil, err
	}
	return s.budgeted(&trackedStream{Stream: st, s: s}), nil
}

// budgeted makes the writes of a stream keep to the budget, if there is one.
func (s *Session) budgeted(st net.Conn) net.Conn {
	if s.arrivals == nil {
		return st
	}
	return &budgetStream{Conn: st, arrivals: s.arrivals}
}

// trackedStream is a yamux stream (deadlines included) whose Close
// leaves the session's active count once.
type trackedStream struct {
	*yamux.Stream
	s    *Session
	once sync.Once
}

func (t *trackedStream) Close() error {
	t.once.Do(func() { t.s.active.Add(-1) })
	return t.Stream.Close()
}

// StreamOpener opens a raw stream to an agent whose link lives
// elsewhere: the bytes written go to the agent as if written on a
// fresh yamux stream of its link, StreamHeader first.
type StreamOpener func(ctx context.Context) (io.ReadWriteCloser, error)

// NewRemoteSession returns a Session whose streams open through
// opener: a link held by another server replica. linkSessionID is that
// link's id. Open and OpenContext behave as on a local session; Accept
// fails and Close is a no-op (the owning replica holds the link).
func NewRemoteSession(opener StreamOpener, linkSessionID string) *Session {
	return &Session{opener: opener, linkSessionID: linkSessionID}
}

// Remote reports whether the session is held by another replica.
func (s *Session) Remote() bool { return s.opener != nil }

// OpenRaw opens a yamux stream on a local session without writing a
// StreamHeader: the replica forwarding the stream writes it, so the
// agent sees exactly what a local caller would have sent.
func (s *Session) OpenRaw() (io.ReadWriteCloser, error) {
	if s.opener != nil {
		return nil, errors.New("link: OpenRaw on a remote session")
	}
	stream, err := s.openTracked()
	if err != nil {
		return nil, fmt.Errorf("link: open stream: %w", err)
	}
	return stream, nil
}

// NewClientSession wraps conn in the client role of yamux. The
// caller retains ownership of conn but Session.Close will close
// the yamux layer (which closes conn) — double-closing conn is
// safe on most net.Conn implementations.
func NewClientSession(conn net.Conn) (*Session, error) {
	return newSession(conn, yamux.Client)
}

// NewLimitedClientSession is NewClientSession for a peer with a
// NewLimitedServerSession: with waiting streams not accepted yet, the next one
// waits here. The peer would reset it.
func NewLimitedClientSession(conn net.Conn, waiting int) (*Session, error) {
	return newSession(conn, func(conn io.ReadWriteCloser, cfg *yamux.Config) (*yamux.Session, error) {
		cfg.AcceptBacklog = waiting
		return yamux.Client(conn, cfg)
	})
}

// NewServerSession is the counterpart used on the server side of
// the connection.
func NewServerSession(conn net.Conn) (*Session, error) {
	return newSession(conn, yamux.Server)
}

// NewLimitedServerSession is NewServerSession for a peer that is not
// trusted with memory: at most waiting of its streams wait to be accepted,
// and one that this side has closed is dropped after closing if the peer
// does not close it too.
func NewLimitedServerSession(conn net.Conn, waiting int, closing time.Duration) (*Session, error) {
	return newSession(conn, func(conn io.ReadWriteCloser, cfg *yamux.Config) (*yamux.Session, error) {
		cfg.AcceptBacklog, cfg.StreamCloseTimeout = waiting, closing
		return yamux.Server(conn, cfg)
	})
}

func newSession(conn net.Conn, mux func(io.ReadWriteCloser, *yamux.Config) (*yamux.Session, error)) (*Session, error) {
	cfg := yamux.DefaultConfig()
	cfg.LogOutput = io.Discard // silence yamux's periodic info logs
	s := &Session{counted: &countedConn{Conn: conn}}
	if c, ok := conn.(*secureConn); ok && c.budget {
		cfg.MaxStreamWindowSize = sharedWindow
		s.arrivals = &arrivals{budget: newBudget(), open: s.openArrivals}
	}
	sess, err := mux(s.counted, cfg)
	if err != nil {
		return nil, fmt.Errorf("link: yamux: %w", err)
	}
	s.sess = sess
	return s, nil
}

// Ping measures one round trip to the peer, with a ping of the
// multiplexer itself: every peer answers it, whatever its version, and
// no stream is involved.
func (s *Session) Ping() (time.Duration, error) {
	if s.opener != nil {
		return 0, errors.New("link: Ping on a remote session")
	}
	return s.sess.Ping()
}

// SetLinkSessionID stamps the per-link logging id on this session.
// Called by the server's AgentLinkService once the agent registers;
// the value is then echoed automatically in every StreamHeader
// produced by Open. Idempotent — safe to call again on a reconnect
// path that reuses the Session pointer.
func (s *Session) SetLinkSessionID(id string) {
	s.mu.Lock()
	s.linkSessionID = id
	s.mu.Unlock()
}

// LinkSessionID returns the per-link logging id. Empty when not yet
// set (e.g. the agent side, or before Register on the server side).
func (s *Session) LinkSessionID() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.linkSessionID
}

// Close tears down the yamux session (and the underlying conn).
// Pending streams get io.EOF on subsequent reads.
func (s *Session) Close() error {
	if s.opener != nil {
		return nil
	}
	if s.client {
		notifyState(StateDisconnected)
	}
	return s.sess.Close()
}

// Open initiates a new yamux stream and writes a StreamHeader
// carrying the supplied type, correlation id, and pre-marshalled
// service-specific metadata (often a ProcessOpenRequest, RpcRequest,
// etc. — the caller marshals with marshalMeta).
// The per-link logging id is taken off the Session itself so every
// stream over the same session inherits the same value without the
// caller threading it through.
//
// The returned ReadWriteCloser is the live stream; the caller is
// responsible for reading the peer's accept/reject reply (one
// WriteFrame of StreamResponse, not yet wired) and then issuing
// service-specific I/O.
func (s *Session) Open(t v2pb.StreamType, metadata []byte, correlationID string) (io.ReadWriteCloser, error) {
	return s.OpenContext(context.Background(), t, metadata, correlationID)
}

// OpenContext is Open that also stamps the W3C trace context of the
// span in ctx on the StreamHeader, so the peer's spans for this
// stream join the caller's trace (nothing is added when tracing is
// off). The stream is bound to ctx until it is closed: when ctx ends, its
// reads and writes fail at once, also those already waiting, and it is
// closed. An error wrapping *NotSentError means the header, and with it
// metadata, never left; after another one the peer may have it.
func (s *Session) OpenContext(ctx context.Context, t v2pb.StreamType, metadata []byte, correlationID string) (io.ReadWriteCloser, error) {
	var (
		stream io.ReadWriteCloser
		err    error
	)
	if s.opener != nil {
		stream, err = s.opener(ctx)
	} else {
		stream, err = s.openTracked()
	}
	if err != nil {
		return nil, &NotSentError{Err: fmt.Errorf("link: open stream: %w", err)}
	}
	stream = bindStream(ctx, stream)
	hdr := &v2pb.StreamHeader{
		Type:          t,
		Metadata:      metadata,
		CorrelationId: correlationID,
		LinkSessionId: s.LinkSessionID(),
		TraceContext:  injectTraceContext(ctx),
	}
	payload, err := encodeFrame(hdr)
	if err != nil {
		_ = stream.Close()
		return nil, &NotSentError{Err: fmt.Errorf("link: write header: %w", err)}
	}
	if err := writeFramePayload(stream, payload); err != nil {
		_ = stream.Close()
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return nil, fmt.Errorf("link: write header: %w", err)
	}
	return stream, nil
}

// boundStream is a stream that ends with a context.
type boundStream struct {
	io.ReadWriteCloser
	stop func() bool
}

// bindStream ends stream when ctx does.
func bindStream(ctx context.Context, stream io.ReadWriteCloser) io.ReadWriteCloser {
	return &boundStream{ReadWriteCloser: stream, stop: context.AfterFunc(ctx, func() { EndStream(stream) })}
}

// Close closes the stream; ctx no longer matters then.
func (b *boundStream) Close() error {
	b.stop()
	return b.ReadWriteCloser.Close()
}

// SetDeadline passes the deadline on, for EndStream.
func (b *boundStream) SetDeadline(t time.Time) error {
	if d, ok := b.ReadWriteCloser.(interface{ SetDeadline(time.Time) error }); ok {
		return d.SetDeadline(t)
	}
	return nil
}

// SetReadDeadline passes the deadline on: it ends a read and leaves the
// stream usable, for example to send on.
func (b *boundStream) SetReadDeadline(t time.Time) error {
	if d, ok := b.ReadWriteCloser.(interface{ SetReadDeadline(time.Time) error }); ok {
		return d.SetReadDeadline(t)
	}
	return errNoDeadline
}

// SetWriteDeadline is SetReadDeadline for writes.
func (b *boundStream) SetWriteDeadline(t time.Time) error {
	if d, ok := b.ReadWriteCloser.(interface{ SetWriteDeadline(time.Time) error }); ok {
		return d.SetWriteDeadline(t)
	}
	return errNoDeadline
}

var errNoDeadline = errors.New("link: the stream has no deadlines")

// EndStream closes stream and ends the reads and writes waiting on it.
// Close alone does not: it only says that this side sends no more, and a
// read would wait for a peer that stays silent.
func EndStream(stream io.Closer) {
	if d, ok := stream.(interface{ SetDeadline(time.Time) error }); ok {
		_ = d.SetDeadline(time.Unix(1, 0))
	}
	_ = stream.Close()
}

// Accept blocks for the next incoming stream, reads and parses its
// StreamHeader, and returns both to the caller. Caller decides
// whether to handle or reject based on StreamHeader.Type and then
// continues reading per-stream-type frames. An accepted stream is
// just a raw io.ReadWriteCloser; any further framing is the
// handler's responsibility.
//
// Returns io.EOF when the peer has closed the session cleanly.
func (s *Session) Accept() (*v2pb.StreamHeader, io.ReadWriteCloser, error) {
	for {
		raw, err := s.AcceptRaw()
		if err != nil {
			return nil, nil, err
		}
		hdr, stream, err := s.Begin(raw)
		if err != nil {
			_ = raw.Close()
			return nil, nil, err
		}
		if IsArrivals(hdr) {
			go ServeArrivals(raw)
			continue
		}
		return hdr, stream, nil
	}
}

// AcceptRaw is Accept without reading the StreamHeader: the caller does
// so with Begin, and the streams after this one do not wait for it. The
// caller also serves the link's own streams (IsArrivals).
func (s *Session) AcceptRaw() (net.Conn, error) {
	if s.opener != nil {
		return nil, errors.New("link: Accept on a remote session")
	}
	stream, err := s.sess.AcceptStream()
	if err != nil {
		if errors.Is(err, yamux.ErrSessionShutdown) {
			return nil, io.EOF
		}
		return nil, fmt.Errorf("link: accept stream: %w", err)
	}
	return stream, nil
}

// Begin reads the StreamHeader of a stream from AcceptRaw, and returns the
// stream to go on with.
func (s *Session) Begin(stream net.Conn) (*v2pb.StreamHeader, net.Conn, error) {
	return s.BeginMax(stream, FrameMaxBytes)
}

// BeginMax is Begin for a header of at most limit bytes.
func (s *Session) BeginMax(stream net.Conn, limit uint32) (*v2pb.StreamHeader, net.Conn, error) {
	var hdr v2pb.StreamHeader
	if err := readFrameMax(stream, &hdr, limit); err != nil {
		return nil, nil, fmt.Errorf("link: read header: %w", err)
	}
	// Mirror the link-session id back onto the Session the first time
	// we see one. Lets the agent side learn its server-assigned id
	// from the very first stream the server opens — typically the
	// initial sysinfo refresh, fired right after link.connected
	// — so subsequent agent-initiated streams (events) carry it too
	// without a dedicated Hello frame.
	if id := hdr.GetLinkSessionId(); id != "" && s.LinkSessionID() == "" {
		s.SetLinkSessionID(id)
	}
	return &hdr, s.budgeted(stream), nil
}

// marshalMeta is a tiny convenience wrapper so callers don't have
// to import google.golang.org/protobuf just to produce the bytes
// for StreamHeader.Metadata. Returns nil + nil for a nil message.
func marshalMeta(m proto.Message) ([]byte, error) {
	if m == nil {
		return nil, nil
	}
	return proto.Marshal(m)
}

// unmarshalMeta is the inverse. Treats an empty metadata slice as
// a no-op (the header had no service-specific payload attached).
func unmarshalMeta(b []byte, m proto.Message) error {
	if len(b) == 0 {
		return nil
	}
	return proto.Unmarshal(b, m)
}

// SendDrain tells the agent the server is draining (#438): one
// STREAM_TYPE_LINK_DRAIN stream carrying LinkDrain. It waits (up to
// wait) for the agent to close the stream, so the frame is delivered
// before the caller closes the link. An agent that predates the stream
// type rejects it, which is just as good. It bypasses BeginMove.
func (s *Session) SendDrain(reconnectWithin time.Duration, reason string, wait time.Duration) error {
	if s.opener != nil {
		return errors.New("link: SendDrain on a remote session")
	}
	st, err := s.sess.OpenStream()
	if err != nil {
		return fmt.Errorf("link: open drain stream: %w", err)
	}
	defer func() { _ = st.Close() }()
	meta, err := proto.Marshal(&v2pb.LinkDrain{
		ReconnectWithinMs: uint32(reconnectWithin.Milliseconds()), //nolint:gosec // G115: a few seconds
		Reason:            reason,
	})
	if err != nil {
		return err
	}
	if err := WriteFrame(st, &v2pb.StreamHeader{
		Type: v2pb.StreamType_STREAM_TYPE_LINK_DRAIN, Metadata: meta, LinkSessionId: s.LinkSessionID(),
	}); err != nil {
		return fmt.Errorf("link: write drain header: %w", err)
	}
	_ = st.SetReadDeadline(time.Now().Add(wait))
	_, _ = io.Copy(io.Discard, st)
	return nil
}

package link

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/coder/websocket"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// StreamHandler handles one accepted stream, on a goroutine of its own. The
// stream is closed when it returns.
type StreamHandler func(ctx context.Context, hdr *v2pb.StreamHeader, stream io.ReadWriteCloser)

// Accept upgrades r to a WebSocket (requiring the link subprotocol)
// and runs the server side of the Noise handshake. The caller decides
// on the returned peer's identity and must call Peer.Respond (or
// Peer.Close) exactly once.
func Accept(w http.ResponseWriter, r *http.Request, cfg ServerConfig) (*Peer, error) {
	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		Subprotocols: []string{Subprotocol},
	})
	if err != nil {
		return nil, fmt.Errorf("link: ws upgrade: %w", err)
	}
	if c.Subprotocol() != Subprotocol {
		_ = c.Close(websocket.StatusPolicyViolation, "link subprotocol "+Subprotocol+" required")
		return nil, errors.New("link: peer did not offer subprotocol " + Subprotocol)
	}
	// The background context is intentional: the returned connection
	// outlives the handshake and yamux drives its own deadlines.
	nc := websocket.NetConn(context.Background(), c, websocket.MessageBinary)
	return ServerHandshake(nc, cfg)
}

// ServeOptions configures Serve.
type ServeOptions struct {
	ServerConfig
	// Authorize decides on the authenticated peer. Nil accepts every
	// peer that completed the handshake.
	Authorize func(*Peer) Welcome
}

// Serve accepts a WebSocket, runs the handshake, asks opts.Authorize and gives
// each new stream to handler, until the session closes. It returns nil when
// the peer was refused or closed it. The server uses Accept, to register its
// sessions; Serve is for tests.
func Serve(ctx context.Context, w http.ResponseWriter, r *http.Request, opts ServeOptions, handler StreamHandler) error {
	if handler == nil {
		return errors.New("link: Serve: handler required")
	}
	peer, err := Accept(w, r, opts.ServerConfig)
	if err != nil {
		return err
	}
	welcome := Welcome{Status: WelcomeOK}
	if opts.Authorize != nil {
		welcome = opts.Authorize(peer)
	}
	conn, err := peer.Respond(welcome)
	if err != nil || conn == nil {
		return err
	}
	sess, err := NewServerSession(conn)
	if err != nil {
		_ = conn.Close()
		return err
	}
	defer func() { _ = sess.Close() }()

	// Accept loop. Each accepted stream gets its own goroutine so a
	// slow handler can't starve the loop. The loop exits when the
	// peer closes the session (io.EOF from Accept) or ctx cancels.
	acceptCtx, cancelAccept := context.WithCancel(ctx)
	defer cancelAccept()
	go func() {
		<-acceptCtx.Done()
		_ = sess.Close()
	}()

	for {
		hdr, stream, err := sess.Accept()
		if err != nil {
			if errors.Is(err, io.EOF) || acceptCtx.Err() != nil {
				// Yamux returns a non-EOF error when the session is
				// torn down by our own Close from the ctx goroutine
				// above — treat that the same as EOF.
				return nil
			}
			return err
		}
		go func(h *v2pb.StreamHeader, s io.ReadWriteCloser) {
			defer func() { _ = s.Close() }()
			handler(acceptCtx, h, s)
		}(hdr, stream)
	}
}

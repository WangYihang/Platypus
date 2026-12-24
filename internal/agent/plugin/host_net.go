package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"sync/atomic"
	"time"

	extism "github.com/extism/go-sdk"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

// Raw outgoing TCP, with CapNetDial. No system plugin asks for it.
//
//   - host_net_dial(spec_json) -> {handle, resolved_addr} dials a target
//     that capabilities.net.dial.targets allows.
//   - host_net_relay(handle) -> ok|error carries bytes between it and the
//     active stream, without framing, until one side closes.
//   - host_net_close(handle) -> ok|error

// netDialRequest is the JSON arg for host_net_dial.
type netDialRequest struct {
	Target        string `json:"target"`
	DialTimeoutMS uint32 `json:"dial_timeout_ms,omitempty"`
}

type netDialSpawnResponse struct {
	Handle       uint32 `json:"handle"`
	ResolvedAddr string `json:"resolved_addr"`
}

// netHandle is a connection that a plugin dialed or accepted, or a listener.
// host_net_close closes either; a connection ends with its relay too.
type netHandle struct {
	id      uint32
	conn    net.Conn
	relayed atomic.Bool

	// listener is non-nil for entries created by host_net_listen.
	// Mutually exclusive with conn — a single handle is either an
	// accepted/dialed conn OR a listener, never both.
	listener *net.TCPListener
}

func (pctx *pluginCtx) nextNetHandleID() uint32 {
	return atomic.AddUint32(&pctx.netHandleCounter, 1)
}

// hostNetDial validates + dials. Returns {handle, resolved_addr} on
// success.
func (pctx *pluginCtx) hostNetDial(ctx context.Context, p *extism.CurrentPlugin, stack []uint64) {
	if !pctx.granted[pluginbundle.CapNetDial] {
		returnEnvelope(p, stack, denied("net.dial"))
		return
	}
	raw, err := readStringArg(p, stack[0])
	if err != nil {
		returnEnvelope(p, stack, failed("read_arg: "+err.Error()))
		return
	}
	var req netDialRequest
	if err := json.Unmarshal([]byte(raw), &req); err != nil {
		returnEnvelope(p, stack, failed("decode_request: "+err.Error()))
		return
	}
	if req.Target == "" {
		returnEnvelope(p, stack, failed("empty_target"))
		return
	}
	if pctx.manifest.Capabilities.NetDial == nil {
		returnEnvelope(p, stack, denied("net.dial (no manifest spec)"))
		return
	}
	// matchAny accepts glob patterns (`*.example.com:22`,
	// `10.0.0.?:443`) on top of the literal-or-`*` form. pathSep=0
	// because targets are host:port pairs, not paths — `*` means any
	// chars including `.` and `:`.
	if !matchAny(pctx.manifest.Capabilities.NetDial.Targets, req.Target, 0) {
		returnEnvelope(p, stack, denied("target_not_in_allowlist: "+req.Target))
		return
	}

	if refusal := pctx.netHandlesFull(); refusal != nil {
		returnEnvelope(p, stack, *refusal)
		return
	}

	timeout := defaultNetDialTimeout
	if req.DialTimeoutMS > 0 {
		timeout = time.Duration(req.DialTimeoutMS) * time.Millisecond
	}
	dialCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var d net.Dialer
	conn, err := d.DialContext(dialCtx, "tcp", req.Target)
	if err != nil {
		returnEnvelope(p, stack, failed("dial: "+err.Error()))
		return
	}

	pctx.netMu.Lock()
	if pctx.netHandles == nil {
		pctx.netHandles = make(map[uint32]*netHandle)
	}
	h := &netHandle{
		id:   pctx.nextNetHandleID(),
		conn: conn,
	}
	pctx.netHandles[h.id] = h
	pctx.netMu.Unlock()

	returnEnvelope(p, stack, okData(netDialSpawnResponse{
		Handle:       h.id,
		ResolvedAddr: conn.RemoteAddr().String(),
	}))
}

// defaultNetDialTimeout is the dial deadline applied when the plugin
// doesn't request a specific value. Picked to be permissive enough
// for cross-region links while still bounding a stuck SYN.
const defaultNetDialTimeout = 10 * time.Second

// hostNetRelay splices the dialed conn ↔ the active stream's wire
// raw bytes until either side closes. Pure byte splice — no framing.
func (pctx *pluginCtx) hostNetRelay(ctx context.Context, p *extism.CurrentPlugin, stack []uint64) {
	if !pctx.granted[pluginbundle.CapNetDial] {
		returnEnvelope(p, stack, denied("net.dial"))
		return
	}
	id, err := readUint32Arg(p, stack[0])
	if err != nil {
		returnEnvelope(p, stack, failed("read_arg: "+err.Error()))
		return
	}
	pctx.netMu.Lock()
	h := pctx.netHandles[id]
	pctx.netMu.Unlock()
	if h == nil {
		returnEnvelope(p, stack, failed("unknown_handle"))
		return
	}
	if !h.relayed.CompareAndSwap(false, true) {
		returnEnvelope(p, stack, failed("already_relayed"))
		return
	}
	s := pctx.activeStream()
	if s == nil || s.wire == nil {
		returnEnvelope(p, stack, failed("stream_not_legacy_bridge"))
		return
	}
	wire := s.wire
	moved := true
	s.clock.pause()
	defer s.clock.resume(&moved)
	defer context.AfterFunc(ctx, func() { _ = h.conn.Close() })()

	// Copy both ways; the side that ends first ends the other. Closing the
	// dialed connection unblocks its reader; the wire is closed by the
	// dispatcher.
	done := make(chan struct{}, 2)
	go func() {
		_, _ = io.Copy(h.conn, wire)
		_ = h.conn.Close()
		done <- struct{}{}
	}()
	go func() {
		_, _ = io.Copy(wire, h.conn)
		done <- struct{}{}
	}()
	<-done
	<-done

	pctx.netMu.Lock()
	delete(pctx.netHandles, id)
	pctx.netMu.Unlock()

	returnEnvelope(p, stack, envelope{Ok: true})
}

// hostNetClose closes a connection or a listener. It takes CapNetDial or
// CapNetListen: the plugin only gives back what it had opened with one of
// them.
func (pctx *pluginCtx) hostNetClose(_ context.Context, p *extism.CurrentPlugin, stack []uint64) {
	if !pctx.granted[pluginbundle.CapNetDial] && !pctx.granted[pluginbundle.CapNetListen] {
		returnEnvelope(p, stack, denied("net.dial or net.listen"))
		return
	}
	id, err := readUint32Arg(p, stack[0])
	if err != nil {
		returnEnvelope(p, stack, failed("read_arg: "+err.Error()))
		return
	}
	pctx.netMu.Lock()
	h := pctx.netHandles[id]
	delete(pctx.netHandles, id)
	pctx.netMu.Unlock()
	if h == nil {
		returnEnvelope(p, stack, failed("unknown_handle"))
		return
	}
	if h.conn != nil {
		_ = h.conn.Close()
	}
	if h.listener != nil {
		_ = h.listener.Close()
	}
	returnEnvelope(p, stack, envelope{Ok: true})
}

// netListenRequest is the JSON arg for host_net_listen. The bind
// addr is matched against capabilities.net.listen.binds via the
// same matchAny glob the dial allowlist uses.
type netListenRequest struct {
	Bind string `json:"bind"`
}

type netListenResponse struct {
	Handle    uint32 `json:"handle"`
	BoundAddr string `json:"bound_addr"`
}

// hostNetListen listens on a TCP address and returns a handle for
// host_net_accept. With port 0 the system picks one, and BoundAddr says which.
func (pctx *pluginCtx) hostNetListen(ctx context.Context, p *extism.CurrentPlugin, stack []uint64) {
	if !pctx.granted[pluginbundle.CapNetListen] {
		returnEnvelope(p, stack, denied("net.listen"))
		return
	}
	raw, err := readStringArg(p, stack[0])
	if err != nil {
		returnEnvelope(p, stack, failed("read_arg: "+err.Error()))
		return
	}
	var req netListenRequest
	if err := json.Unmarshal([]byte(raw), &req); err != nil {
		returnEnvelope(p, stack, failed("decode_request: "+err.Error()))
		return
	}
	if req.Bind == "" {
		returnEnvelope(p, stack, failed("empty_bind"))
		return
	}
	if pctx.manifest.Capabilities.NetListen == nil {
		returnEnvelope(p, stack, denied("net.listen (no manifest spec)"))
		return
	}
	if !matchAny(pctx.manifest.Capabilities.NetListen.Binds, req.Bind, 0) {
		returnEnvelope(p, stack, denied("bind_not_in_allowlist: "+req.Bind))
		return
	}

	if refusal := pctx.netHandlesFull(); refusal != nil {
		returnEnvelope(p, stack, *refusal)
		return
	}

	l, err := (&net.ListenConfig{}).Listen(ctx, "tcp", req.Bind)
	if err != nil {
		returnEnvelope(p, stack, failed("listen: "+err.Error()))
		return
	}

	ln := l.(*net.TCPListener)

	pctx.netMu.Lock()
	if pctx.netHandles == nil {
		pctx.netHandles = make(map[uint32]*netHandle)
	}
	h := &netHandle{
		id:       pctx.nextNetHandleID(),
		listener: ln,
	}
	pctx.netHandles[h.id] = h
	pctx.netMu.Unlock()

	returnEnvelope(p, stack, okData(netListenResponse{
		Handle:    h.id,
		BoundAddr: ln.Addr().String(),
	}))
}

type netAcceptResponse struct {
	ConnHandle uint32 `json:"conn_handle"`
	PeerAddr   string `json:"peer_addr"`
}

// netAcceptRequest is the JSON arg for host_net_accept: the handle alone, as in
// host_net_relay, or with a limit for the wait.
type netAcceptRequest struct {
	Handle    uint32 `json:"handle"`
	TimeoutMS uint32 `json:"timeout_ms,omitempty"`
}

func (r *netAcceptRequest) UnmarshalJSON(b []byte) error {
	if json.Unmarshal(b, &r.Handle) == nil {
		return nil
	}
	type plain netAcceptRequest
	return json.Unmarshal(b, (*plain)(r))
}

// hostNetAccept waits for the next connection of a listener and returns a
// handle for host_net_relay. The instance runs nothing else meanwhile. After
// timeout_ms, or 10 seconds, it returns accept_timeout and the plugin may call
// it again; the end of the call or stream ends the wait too.
func (pctx *pluginCtx) hostNetAccept(ctx context.Context, p *extism.CurrentPlugin, stack []uint64) {
	if !pctx.granted[pluginbundle.CapNetListen] {
		returnEnvelope(p, stack, denied("net.listen"))
		return
	}
	raw, err := readStringArg(p, stack[0])
	if err != nil {
		returnEnvelope(p, stack, failed("read_arg: "+err.Error()))
		return
	}
	var req netAcceptRequest
	if err := json.Unmarshal([]byte(raw), &req); err != nil {
		returnEnvelope(p, stack, failed("decode_request: "+err.Error()))
		return
	}
	pctx.netMu.Lock()
	h := pctx.netHandles[req.Handle]
	pctx.netMu.Unlock()
	if h == nil || h.listener == nil {
		returnEnvelope(p, stack, failed("unknown_listener_handle"))
		return
	}

	if refusal := pctx.netHandlesFull(); refusal != nil {
		returnEnvelope(p, stack, *refusal)
		return
	}

	timeout := defaultNetAcceptTimeout
	if req.TimeoutMS > 0 {
		timeout = time.Duration(req.TimeoutMS) * time.Millisecond
	}
	conn, err := acceptWithin(ctx, h.listener, timeout)
	if errors.Is(err, os.ErrDeadlineExceeded) {
		returnEnvelope(p, stack, failed("accept_timeout"))
		return
	}
	if err != nil {
		// listener.Close() returns "use of closed network
		// connection"; let the wasm see the underlying error so it
		// can decide whether to retry / unwind.
		returnEnvelope(p, stack, failed("accept: "+err.Error()))
		return
	}

	pctx.netMu.Lock()
	connHandle := &netHandle{
		id:   pctx.nextNetHandleID(),
		conn: conn,
	}
	pctx.netHandles[connHandle.id] = connHandle
	pctx.netMu.Unlock()

	returnEnvelope(p, stack, okData(netAcceptResponse{
		ConnHandle: connHandle.id,
		PeerAddr:   conn.RemoteAddr().String(),
	}))
}

const defaultNetAcceptTimeout = 10 * time.Second

// acceptWithin waits for a connection until timeout or the end of ctx. The
// listener stays open.
func acceptWithin(ctx context.Context, ln *net.TCPListener, timeout time.Duration) (net.Conn, error) {
	if err := ln.SetDeadline(time.Now().Add(timeout)); err != nil {
		return nil, err
	}
	defer context.AfterFunc(ctx, func() { _ = ln.SetDeadline(time.Now()) })()
	return ln.Accept()
}

// reapNetHandles iterates any orphaned conns + listeners and closes
// them. Called by loaded.close so a plugin that crashed mid-relay
// doesn't leak a long-lived TCP conn or a bound port.
func (pctx *pluginCtx) reapNetHandles() {
	pctx.netMu.Lock()
	handles := pctx.netHandles
	pctx.netHandles = nil
	pctx.netMu.Unlock()
	for _, h := range handles {
		if h.conn != nil {
			_ = h.conn.Close()
		}
		if h.listener != nil {
			_ = h.listener.Close()
		}
	}
}

// (silence unused-decl for fmt; keeping it on hand for richer error
// returns once the relay's failure surface gets exercised.)
var _ = fmt.Errorf

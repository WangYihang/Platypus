package cluster

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"testing"
	"time"

	"github.com/hashicorp/yamux"

	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Version skew (#438): during a rolling upgrade replicas of release N
// and N-1 (or N+1) share the cluster. These tests stand in for the
// other release with hand-written frames.

const testSecret = "0123456789abcdef0123456789abcdef-secret"

// rawPeer dials n's channel the way another release would: hello is
// sent verbatim, requests are raw JSON.
func rawPeer(t *testing.T, addr, hello string) *yamux.Session {
	t.Helper()
	raw, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	conn, reply, err := link.ReplicaClientHandshake(raw, link.ReplicaPSK([]byte(testSecret)), []byte(hello))
	if err != nil {
		t.Fatalf("handshake: %v", err)
	}
	var h map[string]any
	if err := json.Unmarshal(reply, &h); err != nil || h["proto"] != float64(1) {
		t.Fatalf("hello reply %s (%v); want proto 1", reply, err)
	}
	sess, err := yamux.Client(conn, yamuxConfig())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sess.Close() })
	return sess
}

func rawRequest(t *testing.T, sess *yamux.Session, req string) (map[string]any, *yamux.Stream) {
	t.Helper()
	st, err := sess.OpenStream()
	if err != nil {
		t.Fatal(err)
	}
	b := []byte(req)
	frame := append([]byte{0, 0, byte(len(b) >> 8), byte(len(b))}, b...)
	if _, err := st.Write(frame); err != nil {
		t.Fatal(err)
	}
	var resp map[string]any
	if err := readFrame(st, &resp); err != nil {
		t.Fatalf("%s: %v", req, err)
	}
	return resp, st
}

func TestChannelToleratesOlderAndNewerPeers(t *testing.T) {
	db := openDB(t)
	a := startReplica(t, db, "a", nil)
	fakeAgent(t, a.links, "agent-1")

	// N-1: a hello and requests without the fields added since.
	old := rawPeer(t, a.node.ListenAddr(), `{"replica_id":"old","min":1,"max":1}`)
	if resp, st := rawRequest(t, old, `{"op":"ping"}`); resp["ok"] != true {
		t.Fatalf("old ping: %v", resp)
	} else {
		_ = st.Close()
	}
	resp, st := rawRequest(t, old, `{"op":"agent.stream","agent_id":"agent-1"}`)
	if resp["ok"] != true {
		t.Fatalf("old agent.stream: %v", resp)
	}
	echoThroughForwardedStream(t, st)

	// N+1: a wider version range, fields this release does not know,
	// and an op it does not have. The op is refused, the connection
	// stays usable.
	newer := rawPeer(t, a.node.ListenAddr(), `{"replica_id":"new","boot_id":"b","version":"9.9.9","min":1,"max":2,"zone":"eu-1"}`)
	resp, st = rawRequest(t, newer, `{"v":1,"op":"agent.resume","origin":"new","agent_id":"agent-1","resume_token":"x"}`)
	if resp["ok"] == true || resp["code"] != codeUnsupported {
		t.Fatalf("unknown op: %v; want code %s", resp, codeUnsupported)
	}
	_ = st.Close()
	resp, st = rawRequest(t, newer, `{"v":1,"op":"agent.stream","origin":"new","agent_id":"agent-1","priority":5}`)
	if resp["ok"] != true {
		t.Fatalf("agent.stream with an unknown field after an unknown op: %v", resp)
	}
	echoThroughForwardedStream(t, st)
}

// echoThroughForwardedStream writes a StreamHeader and a payload on a
// forwarded stream to fakeAgent and reads the echo.
func echoThroughForwardedStream(t *testing.T, st io.ReadWriteCloser) {
	t.Helper()
	defer func() { _ = st.Close() }()
	if err := link.WriteFrame(st, headerFor("skew")); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, len("skew:x"))
	if _, err := io.ReadFull(st, buf); err != nil || string(buf) != "skew:x" {
		t.Fatalf("echo %q %v", buf, err)
	}
}

// fakeOldServer is a replica of the previous release: its hello and
// its responses lack every field added since (boot id, version,
// link_session_id). It serves agent.stream by echoing after the
// StreamHeader, like fakeAgent.
func fakeOldServer(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			raw, err := ln.Accept()
			if err != nil {
				return
			}
			go serveOld(raw)
		}
	}()
	return ln.Addr().String()
}

func serveOld(raw net.Conn) {
	conn, _, err := link.ReplicaServerHandshake(raw, link.ReplicaPSK([]byte(testSecret)), func([]byte) ([]byte, error) {
		return []byte(`{"replica_id":"old","min":1,"max":1,"proto":1}`), nil
	})
	if err != nil {
		return
	}
	sess, err := yamux.Server(conn, yamuxConfig())
	if err != nil {
		return
	}
	for {
		st, err := sess.AcceptStream()
		if err != nil {
			return
		}
		go func() {
			var req map[string]any
			if readFrame(st, &req) != nil {
				return
			}
			_ = writeFrame(st, map[string]any{"ok": true})
			var hdr = headerFor("")
			if link.ReadFrame(st, hdr) == nil {
				_, _ = st.Write([]byte(hdr.GetCorrelationId() + ":"))
				_, _ = io.Copy(st, st)
			}
			_ = st.Close()
		}()
	}
}

func TestStreamToOlderReplica(t *testing.T) {
	db := openDB(t)
	b := startReplica(t, db, "b", nil)
	addr := fakeOldServer(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	st, err := b.node.openAgentStream(ctx, addr, "agent-1")
	if err != nil {
		t.Fatalf("open through an N-1 replica: %v", err)
	}
	echoThroughForwardedStream(t, st)
	if err := b.node.Ping(ctx, addr); err != nil {
		t.Fatalf("ping N-1: %v", err)
	}
}

func TestBusToleratesSkew(t *testing.T) {
	db := openDB(t)
	b := NewPGBus(db, "", "me/1", nil)
	got := 0
	b.Subscribe(TopicAgentRegistered, func(json.RawMessage) { got++ })
	for _, payload := range []string{
		`{"v":1,"o":"other/1","t":"agent.registered","d":{"agent_id":"x"}}`,            // N-1: fewer fields
		`{"v":1,"o":"other/1","t":"agent.registered","d":{"agent_id":"x","zone":"z"}}`, // N+1: more fields
		`{"v":1,"o":"other/1","t":"future.topic","d":{"a":1}}`,                         // unknown topic
		`{"v":2,"o":"other/1","t":"agent.registered","d":{}}`,                          // newer envelope
		`not json`,
	} {
		b.deliver([]byte(payload))
	}
	if got != 2 {
		t.Fatalf("delivered %d agent.registered events; want 2", got)
	}

	// The handlers themselves accept the older shapes.
	a := startReplica(t, db, "a", nil)
	fakeAgent(t, a.links, "agent-1")
	a.node.onAgentRegistered(json.RawMessage(`{"agent_id":"agent-1"}`)) // no connected_at: never closes a link
	if _, _, ok := a.links.GetLocal("agent-1"); !ok {
		t.Fatal("an agent.registered without connected_at closed a live link")
	}
	a.node.onAgentsMoving(json.RawMessage(`{"replica_id":"old","agent_ids":["agent-2"]}`)) // no until
	if e, ok := a.node.movingFrom("agent-2"); !ok || time.Until(e.until) > maxMoveWait {
		t.Fatalf("agents.moving without until: %v %+v; want capped at %s", ok, e, maxMoveWait)
	}
}

func headerFor(corr string) *v2pb.StreamHeader {
	return &v2pb.StreamHeader{Type: v2pb.StreamType_STREAM_TYPE_RPC, CorrelationId: corr}
}

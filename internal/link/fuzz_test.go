package link

import (
	"bytes"
	"io"
	"net"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// inputConn is a connection whose peer sends in and reads everything.
type inputConn struct{ in io.Reader }

func (c inputConn) Read(p []byte) (int, error)     { return c.in.Read(p) }
func (inputConn) Write(p []byte) (int, error)      { return len(p), nil }
func (inputConn) Close() error                     { return nil }
func (inputConn) LocalAddr() net.Addr              { return &net.TCPAddr{} }
func (inputConn) RemoteAddr() net.Addr             { return &net.TCPAddr{} }
func (inputConn) SetDeadline(time.Time) error      { return nil }
func (inputConn) SetReadDeadline(time.Time) error  { return nil }
func (inputConn) SetWriteDeadline(time.Time) error { return nil }

// What ReadFrame accepts is within the limit and can be written again.
func FuzzReadFrame(f *testing.F) {
	kinds := []proto.Message{&v2pb.StreamHeader{}, &v2pb.RpcRequest{}, &v2pb.RpcResponse{}, &v2pb.LogBatch{}, &v2pb.MeshEnvelope{}}
	for i, m := range []proto.Message{
		&v2pb.StreamHeader{Type: v2pb.StreamType_STREAM_TYPE_RPC, Metadata: []byte("meta")},
		&v2pb.RpcRequest{Payload: &v2pb.RpcRequest_PluginCall{PluginCall: &v2pb.PluginCallRequest{PluginId: "p", Method: "m"}}},
		&v2pb.RpcResponse{Error: "no"},
	} {
		var b bytes.Buffer
		if err := WriteFrame(&b, m); err != nil {
			f.Fatal(err)
		}
		f.Add(byte(i), b.Bytes())
	}
	f.Add(byte(0), []byte{0xff, 0xff, 0xff, 0xff})
	f.Fuzz(func(t *testing.T, kind byte, in []byte) {
		m := kinds[int(kind)%len(kinds)].ProtoReflect().New().Interface()
		if ReadFrame(bytes.NewReader(in), m) != nil {
			return
		}
		var again bytes.Buffer
		if err := WriteFrame(&again, m); err != nil {
			t.Fatal(err)
		}
		back := m.ProtoReflect().New().Interface()
		if err := ReadFrame(&again, back); err != nil {
			t.Fatal(err)
		}
	})
}

// Nobody gets through a handshake without knowing the server's key.
func FuzzServerHandshake(f *testing.F) {
	key, err := GenerateStaticKey()
	if err != nil {
		f.Fatal(err)
	}
	pre, err := newPreamble(key.Public, "server.example")
	if err != nil {
		f.Fatal(err)
	}
	var first bytes.Buffer
	if err := writeMsg(&first, append(pre.marshal(), make([]byte, 48)...)); err != nil {
		f.Fatal(err)
	}
	f.Add(first.Bytes())
	f.Add([]byte{0xff, 0xff, NoiseWireVersion})
	cfg := ServerConfig{Keys: func(KeyID) (StaticKey, error) { return key, nil }}
	f.Fuzz(func(t *testing.T, in []byte) {
		if _, err := ServerHandshake(inputConn{bytes.NewReader(in)}, cfg); err == nil {
			t.Fatal("handshake done without the key")
		}
		if _, _, err := ReplicaServerHandshake(inputConn{bytes.NewReader(in)}, ReplicaPSK([]byte("secret")),
			func([]byte) ([]byte, error) { return nil, nil }); err == nil {
			t.Fatal("replica handshake done without the secret")
		}
		_, _, _ = OpenEnrollRequest(in, cfg)
	})
}

// A hostile server cannot crash an agent that connects or enrolls.
func FuzzClientHandshake(f *testing.F) {
	key, err := GenerateStaticKey()
	if err != nil {
		f.Fatal(err)
	}
	f.Add(append([]byte{0, 48}, make([]byte, 48)...))
	f.Fuzz(func(t *testing.T, in []byte) {
		cfg := ClientHandshakeConfig{ServerKey: key.Public, Host: "server.example", Static: key}
		if _, _, err := ClientHandshake(inputConn{bytes.NewReader(in)}, cfg); err == nil {
			t.Fatal("handshake done without the key")
		}
		_, opener, err := SealEnrollRequest(key.Public, "server.example", []byte("hello"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := opener.Open(in); err == nil {
			t.Fatal("an answer without the key was accepted")
		}
	})
}

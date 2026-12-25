package core

import (
	"bytes"
	"errors"
	"io"
	"net"
	"os"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/hostuser"
	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// answered is a stream of a user of the host on which the agent sent frames.
func answered(t *testing.T, raw []byte) *answerStream {
	t.Helper()
	server, agent := net.Pipe()
	t.Cleanup(func() { _ = server.Close(); _ = agent.Close() })
	go func() { _, _ = agent.Write(raw) }()
	return &answerStream{ReadWriteCloser: server}
}

func TestAnswerStream_ARefusalIsAnError(t *testing.T) {
	var b bytes.Buffer
	if err := link.WriteFrame(&b, &v2pb.StreamReject{Code: hostuser.CodeNoSuchUser, Message: "no such user: deploy"}); err != nil {
		t.Fatal(err)
	}
	s := answered(t, b.Bytes())
	for range 2 { // it stays one
		var refused *HostUserError
		if err := link.ReadFrame(s, &v2pb.FileReadResponse{}); !errors.As(err, &refused) || refused.Code != hostuser.CodeNoSuchUser || refused.Error() != "no such user: deploy" {
			t.Fatalf("got %v", err)
		}
	}
}

// What is no refusal arrives as it was sent, however it is read.
func TestAnswerStream_PassesAllElseOn(t *testing.T) {
	for name, data := range map[string][]byte{"small": []byte("abc"), "big": bytes.Repeat([]byte("x"), 2*maxReject)} {
		var b bytes.Buffer
		for range 2 {
			if err := link.WriteFrame(&b, &v2pb.FileChunk{Data: data}); err != nil {
				t.Fatal(err)
			}
		}
		// The code of another refusal, such as that of a plugin, is for the caller.
		if err := link.WriteFrame(&b, &v2pb.StreamReject{Code: "handler_unavailable"}); err != nil {
			t.Fatal(err)
		}
		got := make([]byte, b.Len())
		if _, err := io.ReadFull(answered(t, b.Bytes()), got); err != nil || !bytes.Equal(got, b.Bytes()) {
			t.Errorf("%s: other bytes, %v", name, err)
		}
	}
}

// A deadline ends a first read, and what came before it is not lost.
func TestAnswerStream_Deadline(t *testing.T) {
	server, agent := net.Pipe()
	defer func() { _ = server.Close(); _ = agent.Close() }()
	s := &answerStream{ReadWriteCloser: server}
	if err := s.SetReadDeadline(time.Now().Add(50 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	go func() { _, _ = agent.Write([]byte{0, 0}) }()
	p := make([]byte, 8)
	n, err := s.Read(p)
	if n != 2 || err != nil {
		t.Fatalf("first: %d, %v", n, err)
	}
	if _, err = s.Read(p); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("no deadline: %v", err)
	}
	if err := s.SetReadDeadline(time.Time{}); err != nil {
		t.Fatal(err)
	}
	go func() { _, _ = agent.Write([]byte("rest")) }()
	if n, err = s.Read(p); string(p[:n]) != "rest" || err != nil {
		t.Fatalf("afterwards: %q, %v", p[:n], err)
	}
}

// Only programs and files are done as a user of the host. The rest is not sent.
func TestAsUser_OnlyProgramsAndFiles(t *testing.T) {
	as := authz.AsSigned("deploy")
	for n, name := range v2pb.StreamType_name {
		typ := v2pb.StreamType(n)
		want := name == "STREAM_TYPE_RPC" || name == "STREAM_TYPE_PROCESS_OPEN" || name == "STREAM_TYPE_SSH" || len(name) > 17 && name[:17] == "STREAM_TYPE_FILE_"
		if wrapped, _, err := asUser(as, typ, nil); (err == nil) != want || err == nil && wrapped != v2pb.StreamType_STREAM_TYPE_AS_USER {
			t.Errorf("%s: %v, %v", name, wrapped, err)
		}
	}
	if rpcAsUser(&v2pb.RpcRequest{Payload: &v2pb.RpcRequest_PluginCall{}}) || rpcAsUser(&v2pb.RpcRequest{}) {
		t.Error("a call of a plugin is not one of the user")
	}
}

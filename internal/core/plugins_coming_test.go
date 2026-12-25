package core

import (
	"context"
	"errors"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

const noProcess = "plugin_not_installed: com.platypus.sys-process"

// newAgent is a link to an agent that lacks its plugin for the first misses
// streams. tries counts them.
func newAgent(t *testing.T, misses int32) (sess *link.Session, tries *atomic.Int32) {
	t.Helper()
	a, b := net.Pipe()
	made := make(chan *link.Session, 1)
	go func() {
		s, _ := link.NewServerSession(a)
		made <- s
	}()
	agent, err := link.NewClientSession(b)
	if err != nil {
		t.Fatal(err)
	}
	sess, tries = <-made, new(atomic.Int32)
	t.Cleanup(func() { _ = sess.Close(); _ = agent.Close() })
	go func() {
		for {
			hdr, st, err := agent.Accept()
			if err != nil {
				return
			}
			missing := tries.Add(1) <= misses
			go func() {
				defer func() { _ = st.Close() }()
				if hdr.GetType() == v2pb.StreamType_STREAM_TYPE_RPC {
					_ = link.ReadFrame(st, &v2pb.RpcRequest{})
					out := &v2pb.ExecResponse{Stdout: []byte("ran")}
					if missing {
						out = &v2pb.ExecResponse{Error: noProcess}
					}
					_ = link.WriteFrame(st, &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_Exec{Exec: out}})
				} else if missing {
					_ = link.WriteFrame(st, &v2pb.StreamReject{Code: noPlugin, Message: noProcess})
				} else {
					_ = link.WriteFrame(st, &v2pb.ProcessOpenResponse{Pid: 7})
				}
			}()
		}
	}()
	return sess, tries
}

// Both ways to run a program, on a host that lacks the plugin for misses tries.
func TestAPluginThatIsBeingInstalled(t *testing.T) {
	ways := map[string]func(context.Context, *AgentStreams) (done bool, err error){
		"a command": func(ctx context.Context, s *AgentStreams) (bool, error) {
			resp, err := s.CallRPC(ctx, &v2pb.RpcRequest{Payload: &v2pb.RpcRequest_Exec{Exec: &v2pb.ExecRequest{}}}, "c")
			return string(resp.GetExec().GetStdout()) == "ran", err
		},
		"a terminal": func(ctx context.Context, s *AgentStreams) (bool, error) {
			st, err := s.OpenContext(ctx, v2pb.StreamType_STREAM_TYPE_PROCESS_OPEN, nil, "t")
			if err != nil {
				return false, err
			}
			defer func() { _ = st.Close() }()
			var ack v2pb.ProcessOpenResponse
			err = link.ReadFrame(st, &ack)
			return ack.GetPid() == 7, err
		},
	}
	for name, run := range ways {
		t.Run(name+" waits for it", func(t *testing.T) {
			sess, tries := newAgent(t, 1)
			sess.SetPreparing(true)
			if done, err := run(t.Context(), Streams(sess, authz.AsAgent())); !done || err != nil || tries.Load() != 2 {
				t.Errorf("done %v, %v, after %d tries", done, err, tries.Load())
			}
		})
		t.Run(name+" says that it is not there yet", func(t *testing.T) {
			sess, _ := newAgent(t, 1000)
			sess.SetPreparing(true)
			ctx, cancel := context.WithTimeout(t.Context(), pluginPoll/2)
			defer cancel()
			done, err := run(ctx, Streams(sess, authz.AsAgent()))
			if missing, ok := errors.AsType[*PluginMissingError](err); done || !ok || !missing.Coming {
				t.Errorf("done %v, %v", done, err)
			}
		})
		t.Run(name+" does not wait on another host", func(t *testing.T) {
			sess, tries := newAgent(t, 1000)
			start := time.Now()
			done, err := run(t.Context(), Streams(sess, authz.AsAgent()))
			if missing, ok := errors.AsType[*PluginMissingError](err); done || ok && missing.Coming || tries.Load() != 1 || time.Since(start) > pluginWait/2 {
				t.Errorf("done %v, %v, after %d tries", done, err, tries.Load())
			}
		})
	}
}

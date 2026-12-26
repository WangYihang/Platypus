package main

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/agent"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// call is one thing the server asked an agent.
type call struct {
	At   time.Time     `json:"at"`
	Name string        `json:"name"`
	In   int           `json:"in"`
	Out  int           `json:"out"`
	Took time.Duration `json:"took"`
}

// callLog notes every call that an agent answers, one JSON object a line, and
// with payloads set keeps what was asked and answered there.
type callLog struct {
	mu       sync.Mutex
	to       io.Writer
	payloads string
	seen     map[string]int
}

func (l *callLog) note(name string, began time.Time, in, out int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	raw, _ := json.Marshal(call{began, name, in, out, time.Since(began)})
	_, _ = l.to.Write(append(raw, '\n'))
}

// keep stores the first answers to a method.
func (l *callLog) keep(method string, in, out []byte) {
	if l.payloads == "" {
		return
	}
	l.mu.Lock()
	n := l.seen[method]
	if l.seen == nil {
		l.seen = map[string]int{}
	}
	l.seen[method]++
	l.mu.Unlock()
	const most = 3
	if n < most {
		base := filepath.Join(l.payloads, method+"-"+string(rune('0'+n)))
		_ = os.WriteFile(base+".in.json", in, 0o600)
		_ = os.WriteFile(base+".out.json", out, 0o600)
	}
}

func noted[Q, A proto.Message](l *callLog, name string, do func(context.Context, Q) A) func(context.Context, Q) A {
	if do == nil {
		return nil
	}
	return func(ctx context.Context, req Q) A {
		began := time.Now()
		answer := do(ctx, req)
		l.note(name, began, proto.Size(req), proto.Size(answer))
		return answer
	}
}

// wrap has l note what the server asks for through deps.
func (l *callLog) wrap(deps agent.AgentHandlerDeps) agent.AgentHandlerDeps {
	r := &deps.RPC
	r.SysInfo = noted(l, "sys info", r.SysInfo)
	r.Neighbours = noted(l, "neighbours", r.Neighbours)
	r.Exec = noted(l, "exec", r.Exec)
	r.ProcessList = noted(l, "process list", r.ProcessList)
	r.SecurityScan = noted(l, "security scan", r.SecurityScan)
	if do := r.PluginCall; do != nil {
		r.PluginCall = func(ctx context.Context, req *v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
			began := time.Now()
			answer := do(ctx, req)
			name := "plugin " + req.GetMethod()
			if answer.GetError() != "" {
				name += " (error)"
				l.keep(req.GetMethod()+"-error", req.GetPayload(), []byte(answer.GetError()))
			}
			l.note(name, began, len(req.GetPayload()), len(answer.GetPayload()))
			l.keep(req.GetMethod(), req.GetPayload(), answer.GetPayload())
			return answer
		}
	}
	if do := deps.PluginMgmt; do != nil {
		deps.PluginMgmt = func(ctx context.Context, stream io.ReadWriteCloser, req *v2pb.PluginMgmtRequest) error {
			began, counted := time.Now(), &countedStream{ReadWriteCloser: stream}
			err := do(ctx, counted, req)
			name := "plugins: list"
			if req.GetList() == nil {
				name = "plugins: install or other"
			}
			l.note(name, began, counted.in+proto.Size(req), counted.out)
			return err
		}
	}
	return deps
}

type countedStream struct {
	io.ReadWriteCloser
	in, out int
}

func (s *countedStream) Read(b []byte) (int, error) {
	n, err := s.ReadWriteCloser.Read(b)
	s.in += n
	return n, err
}

func (s *countedStream) Write(b []byte) (int, error) {
	n, err := s.ReadWriteCloser.Write(b)
	s.out += n
	return n, err
}

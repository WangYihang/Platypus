package operations

import (
	"context"
	"errors"
	"io"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// The interactive terminal (#441 batch 6) keeps its WebSocket bridge,
// recording and drain handling in the HTTP handler: that is transport
// work. What it needs from here is the decision and the resolution:
// may this caller open a shell on this host, which host is it, is its
// agent connected (here or, with several replicas, on the replica
// holding its link, #425). open_terminal answers that and hands back
// a Terminal, which opens the agent's process stream and nothing else.

// TerminalRequest names the host a terminal opens on.
type TerminalRequest struct {
	HostTarget
}

func (r *TerminalRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// Terminal is an authorized handle on one host's interactive shell.
type Terminal struct {
	// Host is the resolved host; its ProjectID is the project the
	// call was authorized on.
	Host   *storage.Host
	sess   *link.Session
	links  *core.AgentLinkService
	caller Caller
	opened time.Time
}

// OpenShell opens the agent's process stream (a PTY running req). It
// is the only stream a terminal opens.
func (t *Terminal) OpenShell(req *v2pb.ProcessOpenRequest) (io.ReadWriteCloser, error) {
	meta, err := proto.Marshal(req)
	if err != nil {
		return nil, err
	}
	return t.sess.Open(v2pb.StreamType_STREAM_TYPE_PROCESS_OPEN, meta, "terminal-"+t.Host.AgentID)
}

// Moving reports whether the host's agent link is being handed over
// by a draining server (#438), so a terminal it cut is told the
// connection moved.
func (t *Terminal) Moving() bool { return t.links.Moving(t.Host.AgentID) }

// Closed writes the terminal's "shell.close" activity row: its
// lifetime since it was opened and, when runErr is a failure (not a
// cancellation or EOF), the error. The "shell.open" row is the
// operation's own.
func (t *Terminal) Closed(runErr error) {
	dur := time.Since(t.opened).Milliseconds()
	pid := t.Host.ProjectID
	in := activity.Input{
		ProjectID:  &pid,
		Category:   storage.CategorySession,
		Action:     "shell.close",
		TargetType: "agent",
		TargetID:   t.Host.AgentID,
		Outcome:    storage.OutcomeSuccess,
		DurationMs: &dur,
		At:         time.Now().UTC(),
	}
	setActor(&in, &t.caller)
	if runErr != nil && !errors.Is(runErr, context.Canceled) && !errors.Is(runErr, io.EOF) {
		in.Outcome = storage.OutcomeError
		in.Error = runErr.Error()
	}
	activity.Record(in)
}

func (s *Service) registerTerminal() {
	s.OpenTerminal = define(s, Spec{
		Name: "open_terminal", Action: authz.HostsExec, SideEffect: Destructive,
		Audit: &AuditSpec{Category: storage.CategorySession, Action: "shell.open"},
	}, s.openTerminal)
}

func (s *Service) openTerminal(_ context.Context, c *Call, _ *TerminalRequest) (*Terminal, error) {
	agentID, err := needAgent(c)
	if err != nil {
		return nil, err
	}
	if s.links == nil {
		return nil, Errorf(KindUnsupported, "agent links not configured")
	}
	sess, ok := s.links.Get(agentID)
	if !ok {
		return nil, Errorf(KindOffline, "agent %s not connected", agentID)
	}
	return &Terminal{Host: c.Host, sess: sess, links: s.links, caller: *c.Caller, opened: time.Now()}, nil
}

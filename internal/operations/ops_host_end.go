package operations

import (
	"cmp"
	"context"
	"errors"
	"strings"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/resumable"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Stop an agent, or remove a host with its agent (#608, docs/hosts.md).

// agentEndTimeout is how long the agent has to do it.
const agentEndTimeout = time.Minute

// AgentSupervisor is what starts the agent again after it ended.
type AgentSupervisor struct {
	Kind string `json:"kind" enums:"container,systemd,systemd_user,launchd"`
	// Name is the unit or job, if it is known.
	Name string `json:"name,omitempty"`
}

// StoppedAgent says how a stopped agent starts again.
type StoppedAgent struct {
	// StartCommand is run on the host, by the user RunAs.
	StartCommand string `json:"start_command"`
	RunAs        string `json:"run_as,omitempty"`
}

// AgentLeftover is something of the agent that is still on its host.
type AgentLeftover struct {
	Path string `json:"path"`
	// Reason: not_ours, the agent did not make it; program, the agent's
	// program, which somebody else put there; restart, Windows deletes it at
	// its next restart; failed, with why in message.
	Reason  string `json:"reason" enums:"not_ours,program,restart,failed"`
	Message string `json:"message,omitempty"`
}

// RemovedHost says what became of the agent of a removed host.
type RemovedHost struct {
	// Agent: removed, it deleted its files; offline, too_old and no_answer:
	// its files may still be on the host, but the server refuses it.
	Agent string `json:"agent" enums:"removed,offline,too_old,no_answer"`
	// Left is what it did not delete, LeftMore how much there is besides.
	Left     []AgentLeftover `json:"left"`
	LeftMore uint32          `json:"left_more,omitempty"`
	// Supervisor still has to be told not to start the agent.
	Supervisor *AgentSupervisor `json:"supervisor,omitempty"`
}

// AgentSupervised is the cause of a refused stop.
type AgentSupervised struct{ Supervisor AgentSupervisor }

func (e *AgentSupervised) Error() string {
	return strings.TrimSpace(e.Supervisor.Kind + " " + e.Supervisor.Name)
}

func (s *Service) registerHostEnd() {
	s.StopAgent = define(s, Spec{
		Name: "stop_agent", Action: authz.HostsManage, Reach: ReachHost, SideEffect: Destructive, Audit: hostAudit("host.stop"),
	}, s.stopAgent)
	s.RemoveHost = define(s, Spec{
		Name: "remove_host", Action: authz.HostsManage, Reach: ReachHost, SideEffect: Destructive, Audit: hostAudit("host.remove"),
	}, s.removeHost)
}

func (s *Service) stopAgent(ctx context.Context, c *Call, req *HostDecisionRequest) (*StoppedAgent, error) {
	c.setMeta("reason", req.Reason)
	if _, err := needAgent(c); err != nil {
		return nil, err
	}
	if err := s.mayAct(ctx); err != nil {
		return nil, err
	}
	told := s.tellWorkers(ctx, c, ActStopAgent, "")
	reply, done, err := s.endAgent(ctx, c.Host, v2pb.AgentEndRequest_ACTION_STOP)
	defer done()
	told.ended(c.Host.ID, endOf(err))
	if err != nil {
		return nil, err
	}
	out := &StoppedAgent{StartCommand: reply.GetStartCommand(), RunAs: reply.GetRunAs()}
	// The page of the stopped host reads them from there.
	c.setMeta("start_command", TruncateForAudit(out.StartCommand, 1024))
	c.setMeta("run_as", TruncateForAudit(out.RunAs, 256))
	return out, nil
}

// removeHost revokes the certificates of the host's agent and archives the
// host, whether the agent could clean up or not.
func (s *Service) removeHost(ctx context.Context, c *Call, req *HostDecisionRequest) (*RemovedHost, error) {
	// Here only, not again with the write: that would leave it halfway.
	if err := s.mayAct(ctx); err != nil {
		return nil, err
	}
	// Not to be left halfway by somebody who closes the page.
	ctx = context.WithoutCancel(ctx)
	told := s.tellWorkers(ctx, c, ActRemoveHost, "")
	reply, done, err := s.endAgent(ctx, c.Host, v2pb.AgentEndRequest_ACTION_REMOVE)
	// After the revocation: then the agent ends.
	defer done()
	if KindOf(err) == apierror.CodeAlreadyRunning {
		told.ended(c.Host.ID, ActFailed)
		return nil, err
	}
	out := &RemovedHost{Agent: "removed", Left: []AgentLeftover{}}
	switch {
	case err == nil:
		out.LeftMore, out.Supervisor = reply.GetLeftMore(), agentSupervisor(reply)
		for _, l := range reply.GetLeft() {
			out.Left = append(out.Left, AgentLeftover{Path: l.GetPath(), Reason: l.GetReason(), Message: l.GetMessage()})
		}
	case KindOf(err) == apierror.CodeOffline:
		out.Agent = "offline"
	case KindOf(err) == apierror.CodeNeedsAgentUpgrade:
		out.Agent = "too_old"
	default:
		log.Warn("hosts: remove %s: %v", c.Host.ID, err)
		out.Agent = "no_answer"
	}
	c.setMeta("agent", out.Agent)
	if len(out.Left) > 0 {
		paths := make([]string, len(out.Left))
		for i, l := range out.Left {
			paths[i] = l.Path
		}
		c.setMeta("left", TruncateForAudit(strings.Join(paths, "\n"), 1024))
	}
	err = s.decide(ctx, c, req, "remove", s.db.Hosts().Remove)
	told.ended(c.Host.ID, endOf(err))
	if err != nil {
		return nil, err
	}
	s.cancelHostJobs(ctx, c.Host, resumable.ReasonHostArchived)
	s.endHostLinks(c.Host)
	return out, nil
}

func agentSupervisor(reply *v2pb.AgentEndReply) *AgentSupervisor {
	if reply.GetSupervisor() == nil {
		return nil
	}
	return &AgentSupervisor{Kind: reply.GetSupervisor().GetKind(), Name: reply.GetSupervisor().GetName()}
}

// endAgent lets the agent of h stop or remove itself, and returns its answer.
// The agent ends once done is called, which is never nil.
func (s *Service) endAgent(ctx context.Context, h *storage.Host, action v2pb.AgentEndRequest_Action) (reply *v2pb.AgentEndReply, done func(), err error) {
	done = func() {}
	offline := Errorf(apierror.CodeOffline, "the agent of this host is not connected")
	if s.links == nil || h.AgentID == "" {
		return nil, done, offline
	}
	sess, ok := s.links.Get(h.AgentID)
	if !ok {
		return nil, done, offline
	}
	if !plugincompat.Resolve(h.AgentSupport).HasFeature(plugincompat.FeatureAgentEnd) {
		return nil, done, agentEndNeedsUpgrade()
	}
	meta, err := proto.Marshal(&v2pb.AgentEndRequest{Action: action, HostId: h.ID})
	if err != nil {
		return nil, done, err
	}
	ctx, cancel := context.WithTimeout(ctx, agentEndTimeout)
	stream, err := core.Streams(sess, authz.AsAgent()).OpenContext(ctx, v2pb.StreamType_STREAM_TYPE_AGENT_END, meta, "agent-end")
	if err != nil {
		cancel()
		return nil, done, &Error{Kind: apierror.CodeUpstream, Msg: "the agent did not take the request", Err: err}
	}
	done = func() { _ = stream.Close(); cancel() }
	reply = &v2pb.AgentEndReply{}
	if err := link.ReadFrame(stream, reply); err != nil {
		return nil, done, &Error{Kind: apierror.CodeTimeout, Msg: "the agent did not answer; it may have ended", Err: err}
	}
	CleanReported(reply)
	return reply, done, agentEndRefused(reply)
}

func agentEndNeedsUpgrade() *Error {
	return Errorf(apierror.CodeNeedsAgentUpgrade, "the agent on this host is too old to be stopped from here: upgrade it, or stop it on the host")
}

// agentEndRefused is the error for an answer that refuses, or nil.
func agentEndRefused(reply *v2pb.AgentEndReply) error {
	switch msg := cmp.Or(reply.GetMessage(), reply.GetError()); reply.GetError() {
	case "":
		return nil
	case "unsupported_type":
		return agentEndNeedsUpgrade()
	case "busy":
		return Errorf(apierror.CodeAlreadyRunning, "%s", msg)
	case "supervised":
		cause := &AgentSupervised{}
		if by := agentSupervisor(reply); by != nil {
			cause.Supervisor = *by
		}
		return &Error{Kind: apierror.CodeConflict, Msg: msg + ": " + cause.Error(), Err: cause}
	default:
		return AgentError(msg)
	}
}

// cancelHostJobs ends the background jobs of a host that left the fleet.
func (s *Service) cancelHostJobs(ctx context.Context, h *storage.Host, reason string) {
	if s.jobs == nil {
		return
	}
	if _, err := s.jobs.CancelForHost(ctx, h.ID, reason); err != nil && !errors.Is(err, context.Canceled) {
		log.Warn("hosts: %s: cancel jobs: %v", h.ID, err)
	}
}

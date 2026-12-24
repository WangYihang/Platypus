package operations

import (
	"context"
	"errors"
	"io"
	"sync"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// endFixture has the agent of db-a answer with reply, or cut the stream
// without one. ended gets whether its certificate was revoked when the server
// let it end.
func endFixture(t *testing.T, reply *v2pb.AgentEndReply) (f *fixture, asked chan v2pb.AgentEndRequest_Action, ended chan bool) {
	t.Helper()
	f = newFixture(t)
	issueTestCert(t, f, f.dbA.AgentID, 1)
	asked, ended = make(chan v2pb.AgentEndRequest_Action, 1), make(chan bool, 1)
	links := newLinks()
	var answering sync.WaitGroup
	links.Register(f.dbA.AgentID, fakeStreamSession(t, func(hdr *v2pb.StreamHeader, stream io.ReadWriteCloser) {
		answering.Add(1)
		defer answering.Done()
		var req v2pb.AgentEndRequest
		if hdr.Type != v2pb.StreamType_STREAM_TYPE_AGENT_END || proto.Unmarshal(hdr.Metadata, &req) != nil {
			t.Errorf("stream %v", hdr)
			return
		}
		asked <- req.Action
		if reply == nil {
			return
		}
		_ = link.WriteFrame(stream, reply)
		_, _ = io.Copy(io.Discard, stream)
		ended <- certRevoked(t, f, 1)
	}))
	t.Cleanup(answering.Wait) // it reads the database, which closes after this
	f.svc = New(Deps{DB: f.db, Links: links})
	diskSpaceAgent(t, f, plugincompat.FeatureAgentEnd)
	return f, asked, ended
}

func issueTestCert(t *testing.T, f *fixture, agentID string, serial int64) {
	t.Helper()
	tx, err := f.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	err = f.db.IssuedCerts().InsertTx(context.Background(), tx, &storage.IssuedCert{
		Serial: serial, ProjectID: f.dbA.ProjectID, AgentID: agentID, CertPEM: "c", PubKeyPEM: "k",
		IssuedAt: now, NotBefore: now.Add(-time.Minute), NotAfter: now.Add(time.Hour), IssuedReason: "enroll",
	})
	if err := errors.Join(err, tx.Commit()); err != nil {
		t.Fatal(err)
	}
}

func certRevoked(t *testing.T, f *fixture, serial int64) bool {
	t.Helper()
	cert, err := f.db.IssuedCerts().Get(context.Background(), f.dbA.ProjectID, serial)
	if err != nil {
		t.Error(err)
		return false
	}
	return cert.RevokedAt != nil
}

func TestRemoveHost(t *testing.T) {
	left := &v2pb.AgentLeftover{Path: "/usr/local/bin/platypus-agent\x1b[2J", Reason: "program"}
	for name, tc := range map[string]struct {
		reply *v2pb.AgentEndReply
		agent string
		left  int
	}{
		"clean":      {reply: &v2pb.AgentEndReply{}, agent: "removed"},
		"left":       {reply: &v2pb.AgentEndReply{Left: []*v2pb.AgentLeftover{left}, Supervisor: &v2pb.AgentSupervisor{Kind: "container"}}, agent: "removed", left: 1},
		"too old":    {reply: &v2pb.AgentEndReply{Error: "unsupported_type"}, agent: "too_old"},
		"died early": {agent: "no_answer"},
	} {
		t.Run(name, func(t *testing.T) {
			f, asked, ended := endFixture(t, tc.reply)
			req := &HostDecisionRequest{HostTarget: HostTarget{Project: "A", HostID: f.dbA.ID}}
			res, err := f.svc.RemoveHost.Do(t.Context(), f.callers["admin"], req)
			if err != nil || res.Agent != tc.agent || len(res.Left) != tc.left {
				t.Fatalf("result %+v, %v", res, err)
			}
			if tc.left > 0 && (res.Left[0].Path != "/usr/local/bin/platypus-agent[2J" || res.Supervisor.Kind != "container") {
				t.Errorf("result %+v", res)
			}
			if a := <-asked; a != v2pb.AgentEndRequest_ACTION_REMOVE {
				t.Errorf("asked for %v", a)
			}
			if tc.agent == "removed" && !<-ended {
				t.Error("the agent ended before its certificate was revoked")
			}
			if h, _ := f.db.Hosts().GetByID(t.Context(), f.dbA.ID); h.ArchivedAt == nil || !certRevoked(t, f, 1) {
				t.Errorf("archived %v, revoked %v", h.ArchivedAt, certRevoked(t, f, 1))
			}
			// Once more does no harm.
			f.svc = New(Deps{DB: f.db, Links: newLinks()})
			if res, err = f.svc.RemoveHost.Do(t.Context(), f.callers["admin"], req); err != nil || res.Agent != "offline" {
				t.Errorf("again: %+v, %v", res, err)
			}
		})
	}
}

// While an upgrade runs nothing is changed.
func TestRemoveHostDuringAnUpgrade(t *testing.T) {
	f, _, _ := endFixture(t, &v2pb.AgentEndReply{Error: "busy", Message: "an upgrade of the agent is running"})
	_, err := f.svc.RemoveHost.Do(t.Context(), f.callers["admin"], &HostDecisionRequest{HostTarget: HostTarget{Project: "A", HostID: f.dbA.ID}})
	if KindOf(err) != apierror.CodeAlreadyRunning {
		t.Errorf("error %v", err)
	}
	if h, _ := f.db.Hosts().GetByID(t.Context(), f.dbA.ID); h.ArchivedAt != nil || certRevoked(t, f, 1) {
		t.Error("the host was removed")
	}
}

func TestStopAgent(t *testing.T) {
	stop := func(f *fixture) (*StoppedAgent, error) {
		return f.svc.StopAgent.Do(t.Context(), f.callers["admin"], &HostDecisionRequest{HostTarget: HostTarget{Project: "A", HostID: f.dbA.ID}})
	}
	f, asked, ended := endFixture(t, &v2pb.AgentEndReply{StartCommand: "agent --detach", RunAs: "root"})
	res, err := stop(f)
	if err != nil || *res != (StoppedAgent{StartCommand: "agent --detach", RunAs: "root"}) || <-asked != v2pb.AgentEndRequest_ACTION_STOP {
		t.Fatalf("result %+v, %v", res, err)
	}
	if h, _ := f.db.Hosts().GetByID(t.Context(), f.dbA.ID); h.ArchivedAt != nil || <-ended {
		t.Error("a stopped agent lost its host or its certificate")
	}

	f, _, _ = endFixture(t, &v2pb.AgentEndReply{Error: "supervised", Supervisor: &v2pb.AgentSupervisor{Kind: "systemd", Name: "a.service"}})
	var by *AgentSupervised
	if _, err := stop(f); KindOf(err) != apierror.CodeConflict || !errors.As(err, &by) || by.Supervisor.Name != "a.service" {
		t.Errorf("supervised: %v", err)
	}
	diskSpaceAgent(t, f) // an agent without the feature is not asked
	if _, err := stop(f); KindOf(err) != apierror.CodeNeedsAgentUpgrade {
		t.Errorf("too old: %v", err)
	}
	f.svc = New(Deps{DB: f.db, Links: newLinks()})
	if _, err := stop(f); KindOf(err) != apierror.CodeOffline {
		t.Errorf("offline: %v", err)
	}
}

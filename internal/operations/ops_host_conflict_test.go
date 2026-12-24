package operations

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/enrollment"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// enrollAs records the host of agentID enrolling into project A and
// reporting machineID, the way enroll_agent does.
func (f *fixture) enrollAs(t *testing.T, agentID, machineID string, approval storage.HostApprovalStatus) *storage.Host {
	t.Helper()
	ctx := context.Background()
	red := &enrollment.RedeemResult{AgentID: agentID, ProjectID: "A", Outcome: "success"}
	if err := UpsertEnrolledHost(ctx, f.db, red, &v2pb.EnrollRequest{MachineId: machineID, Hostname: "newcomer"}, approval); err != nil {
		t.Fatalf("UpsertEnrolledHost: %v", err)
	}
	h, err := f.db.Hosts().GetByAgentID(ctx, agentID)
	if err != nil {
		t.Fatalf("lookup %s: %v", agentID, err)
	}
	return h
}

func (f *fixture) linkWelcome(t *testing.T, agentID string) string {
	t.Helper()
	l, err := f.svc.AcceptAgentLink.Do(context.Background(), agentCaller(agentID, "A"), &AcceptAgentLinkRequest{Project: "A", AgentID: agentID})
	if err != nil {
		t.Fatalf("accept %s: %v", agentID, err)
	}
	return l.Welcome.Status
}

func (f *fixture) approveHostA(t *testing.T) {
	t.Helper()
	if err := f.db.Hosts().Approve(context.Background(), f.hostA.ID, "u-global-admin", "", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
}

// An agent that enrolls with any token of the project and reports the machine
// id of an approved host must not take over that host: it would get the
// operators' terminals and uploads. It gets a pending row, even with a token
// that approves.
func TestEnrollWithAnotherHostsMachineIDGetsConflictingRow(t *testing.T) {
	for _, approval := range []storage.HostApprovalStatus{storage.HostApprovalPending, storage.HostApprovalApproved} {
		t.Run(string(approval), func(t *testing.T) {
			f := newFixture(t)
			f.approveHostA(t)
			h := f.enrollAs(t, "agent-attacker", f.hostA.MachineID, approval)
			if h.ID == f.hostA.ID {
				t.Fatal("the enrolling agent was bound to the existing host")
			}
			if h.ApprovalStatus != storage.HostApprovalPending || h.ConflictHostID != f.hostA.ID ||
				h.ConflictField != storage.ConflictFieldMachineID {
				t.Fatalf("new row = approval %s conflict %q/%q", h.ApprovalStatus, h.ConflictHostID, h.ConflictField)
			}
			victim, err := f.db.Hosts().GetByID(context.Background(), f.hostA.ID)
			if err != nil {
				t.Fatal(err)
			}
			if victim.AgentID != f.hostA.AgentID || victim.ApprovalStatus != storage.HostApprovalApproved ||
				victim.Hostname != f.hostA.Hostname || victim.MachineID != f.hostA.MachineID {
				t.Fatalf("existing host changed: %+v", victim)
			}
			if got := f.linkWelcome(t, f.hostA.AgentID); got != link.WelcomeOK {
				t.Fatalf("existing host's agent: welcome %s", got)
			}
			if got := f.linkWelcome(t, "agent-attacker"); got != link.WelcomePending {
				t.Fatalf("conflicting agent: welcome %s, want pending", got)
			}
			// Approved as a new host it links, and only as itself.
			if _, err := f.svc.ApproveHost.Do(context.Background(), f.callers["admin"],
				&HostDecisionRequest{HostTarget: HostTarget{Project: "A", HostID: h.ID}}); err != nil {
				t.Fatal(err)
			}
			if got := f.linkWelcome(t, "agent-attacker"); got != link.WelcomeOK {
				t.Fatalf("approved new host: welcome %s", got)
			}
			if got, _ := f.db.Hosts().GetByAgentID(context.Background(), "agent-attacker"); got.ID != h.ID || got.ConflictHostID != "" {
				t.Fatalf("approved new host = %+v", got)
			}
		})
	}
}

// The same agent enrolling again (a retried enrollment reusing its id)
// or refreshing keeps its own row.
func TestSameAgentReenrollKeepsItsRow(t *testing.T) {
	f := newFixture(t)
	f.approveHostA(t)
	h := f.enrollAs(t, f.hostA.AgentID, f.hostA.MachineID, storage.HostApprovalPending)
	if h.ID != f.hostA.ID || h.ApprovalStatus != storage.HostApprovalApproved || h.ConflictHostID != "" || h.Hostname != "newcomer" {
		t.Fatalf("own row = %+v", h)
	}
	if got := f.linkWelcome(t, f.hostA.AgentID); got != link.WelcomeOK {
		t.Fatalf("welcome %s", got)
	}
}

// An archived host enrolled again by another agent stays archived; the
// newcomer waits in the queue as a conflict.
func TestEnrollArchivedHostByAnotherAgentConflicts(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.approveHostA(t)
	if _, err := f.svc.ArchiveHost.Do(ctx, f.callers["admin"], &HostDecisionRequest{HostTarget: HostTarget{Project: "A", HostID: f.hostA.ID}}); err != nil {
		t.Fatal(err)
	}
	h := f.enrollAs(t, "agent-new", f.hostA.MachineID, storage.HostApprovalApproved)
	if h.ID == f.hostA.ID || h.ConflictHostID != f.hostA.ID || h.ApprovalStatus != storage.HostApprovalPending {
		t.Fatalf("new row = %+v", h)
	}
	if got, _ := f.db.Hosts().GetByID(ctx, f.hostA.ID); got.ArchivedAt == nil || got.AgentID != f.hostA.AgentID {
		t.Fatalf("archived host changed: %+v", got)
	}
}

// linkPair registers a live link for agentID and returns the agent's
// end, which sees the server close it.
func linkPair(t *testing.T, links *core.AgentLinkService, agentID string) *link.Session {
	t.Helper()
	clientConn, serverConn := net.Pipe()
	serverCh := make(chan *link.Session, 1)
	go func() {
		s, err := link.NewServerSession(serverConn)
		if err != nil {
			t.Errorf("server session: %v", err)
			close(serverCh)
			return
		}
		serverCh <- s
	}()
	agentSess, err := link.NewClientSession(clientConn)
	if err != nil {
		t.Fatalf("client session: %v", err)
	}
	server := <-serverCh
	t.Cleanup(func() { _ = agentSess.Close(); _ = server.Close() })
	links.Register(agentID, server)
	return agentSess
}

func closedWithin(s *link.Session, d time.Duration) bool {
	done := make(chan struct{})
	go func() {
		for {
			if _, _, err := s.Accept(); err != nil {
				close(done)
				return
			}
		}
	}()
	select {
	case <-done:
		return true
	case <-time.After(d):
		return false
	}
}

func seedAgentCert(t *testing.T, db *storage.DB, agentID string, serial int64) {
	t.Helper()
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := db.IssuedCerts().InsertTx(context.Background(), tx, &storage.IssuedCert{
		Serial: serial, ProjectID: "A", AgentID: agentID, CertPEM: "c", PubKeyPEM: "k",
		IssuedAt: now, NotBefore: now.Add(-time.Minute), NotAfter: now.Add(time.Hour), IssuedReason: "enroll",
	}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

// Replace: the new agent takes over the host's row (id, name, history
// stay), the pending row goes, the old agent's certificate is revoked
// and its live link closed; the decision is audited.
func TestReplaceHost(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	links := core.NewAgentLinkService()
	f.svc = New(Deps{DB: f.db, Links: links})
	rec := activity.New(f.db)
	activity.SetRecorder(rec)
	t.Cleanup(func() { activity.SetRecorder(nil) })

	f.approveHostA(t)
	if err := f.db.Hosts().SetEgressIP(ctx, f.hostA.ID, "198.51.100.7"); err != nil {
		t.Fatal(err)
	}
	seedAgentCert(t, f.db, f.hostA.AgentID, 1)
	seedAgentCert(t, f.db, "agent-reinstalled", 2)
	oldLink := linkPair(t, links, f.hostA.AgentID)
	pending := f.enrollAs(t, "agent-reinstalled", f.hostA.MachineID, storage.HostApprovalPending)

	// Operators cannot decide; admins can.
	req := &ReplaceHostRequest{HostTarget: HostTarget{Project: "A", HostID: pending.ID}, ReplaceHostID: f.hostA.ID, Reason: "reinstalled"}
	if _, err := f.svc.ReplaceHost.Do(ctx, f.callers["operator"], req); KindOf(err) != apierror.CodeForbidden {
		t.Fatalf("operator replace: %v", err)
	}
	res, err := f.svc.ReplaceHost.Do(ctx, f.callers["admin"], req)
	if err != nil {
		t.Fatalf("replace: %v", err)
	}
	x := res.Host
	if x.ID != f.hostA.ID || x.AgentID != "agent-reinstalled" || x.Hostname != f.hostA.Hostname ||
		x.MachineID != f.hostA.MachineID || x.EgressIP != "198.51.100.7" || x.ApprovalStatus != storage.HostApprovalApproved {
		t.Fatalf("replaced host = %+v", x)
	}
	if res.RemovedHostID != pending.ID || res.RevokedCerts != 1 {
		t.Fatalf("result = %+v", res)
	}
	if _, err := f.db.Hosts().GetByID(ctx, pending.ID); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("pending row: %v", err)
	}
	if c, _ := f.db.IssuedCerts().Get(ctx, "A", 1); c.RevokedAt == nil {
		t.Fatal("old agent's certificate not revoked")
	}
	if c, _ := f.db.IssuedCerts().Get(ctx, "A", 2); c.RevokedAt != nil {
		t.Fatal("new agent's certificate revoked")
	}
	if !closedWithin(oldLink, 2*time.Second) {
		t.Fatal("old agent's live link not closed")
	}
	if got := f.linkWelcome(t, "agent-reinstalled"); got != link.WelcomeOK {
		t.Fatalf("new agent welcome %s", got)
	}
	// Nothing to replace any more.
	if _, err := f.svc.ReplaceHost.Do(ctx, f.callers["admin"], req); KindOf(err) != apierror.CodeNotFound {
		t.Fatalf("replace again: %v", err)
	}

	rec.Close()
	rows, _, err := f.db.Activities().List(ctx, storage.ActivityFilter{Actions: []string{"host.replace"}})
	if err != nil {
		t.Fatal(err)
	}
	var ok bool
	for _, a := range rows {
		if a.Outcome == storage.OutcomeSuccess && a.TargetType == "host" && a.TargetID == f.hostA.ID &&
			strings.Contains(a.Meta, `"old_agent_id":"`+f.hostA.AgentID+`"`) && strings.Contains(a.Meta, `"reason":"reinstalled"`) {
			ok = true
		}
	}
	if !ok {
		t.Fatalf("no successful host.replace activity naming the host: %+v", rows)
	}
}

// Replace follows the recorded conflict only.
func TestReplaceHostRequiresRecordedConflict(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	pending := f.enrollAs(t, "agent-new", f.hostA.MachineID, storage.HostApprovalPending)
	admin := f.callers["admin"]
	for name, req := range map[string]*ReplaceHostRequest{
		"other host":   {HostTarget: HostTarget{Project: "A", HostID: pending.ID}, ReplaceHostID: f.dbA.ID},
		"no conflict":  {HostTarget: HostTarget{Project: "A", HostID: f.dbA.ID}, ReplaceHostID: f.hostA.ID},
		"no target id": {HostTarget: HostTarget{Project: "A", HostID: pending.ID}},
	} {
		_, err := f.svc.ReplaceHost.Do(ctx, admin, req)
		if k := KindOf(err); k != apierror.CodeConflict && k != apierror.CodeInvalidArgument {
			t.Errorf("%s: %v, want a conflict or invalid argument", name, err)
		}
	}
	for _, h := range []*storage.Host{f.hostA, f.dbA} {
		if got, _ := f.db.Hosts().GetByID(ctx, h.ID); got.AgentID != h.AgentID {
			t.Errorf("host %s re-bound to %s", h.ID, got.AgentID)
		}
	}
}

// A link closes when the refresh records the agent on a row that is not
// approved (a new pending row, or one conflicting with another agent's
// host). When the refresh wrote none, the stored row counts, and a
// link without any closes too.
func TestAgentLinkAdmittedAfterRefresh(t *testing.T) {
	f := newFixture(t)
	links := core.NewAgentLinkService()
	f.svc = New(Deps{DB: f.db, Links: links})
	f.enrollAs(t, "agent-pending", "m-pending", storage.HostApprovalPending)
	for _, tc := range []struct {
		agentID string
		host    *storage.Host
		admit   bool
		closed  bool
	}{
		{"agent-x", nil, false, true},
		{f.hostA.AgentID, nil, true, false},
		{"agent-pending", nil, false, true},
		{"agent-x", &storage.Host{ApprovalStatus: storage.HostApprovalApproved}, true, false},
		{"agent-x", &storage.Host{ApprovalStatus: storage.HostApprovalPending, ConflictHostID: f.hostA.ID}, false, true},
		{"agent-x", &storage.Host{ApprovalStatus: storage.HostApprovalRejected}, false, true},
	} {
		l := &AgentLink{s: f.svc, agent: authz.Agent{AgentID: tc.agentID, ProjectID: "A"}}
		agent := linkPair(t, links, "agent-x")
		server, ok := links.Get("agent-x")
		if !ok {
			t.Fatal("no link")
		}
		if got := l.admitted(server, tc.host); got != tc.admit {
			t.Errorf("%s, host %+v: admitted %v, want %v", tc.agentID, tc.host, got, tc.admit)
		}
		if got := closedWithin(agent, 200*time.Millisecond); got != tc.closed {
			t.Errorf("%s, host %+v: closed %v, want %v", tc.agentID, tc.host, got, tc.closed)
		}
	}
}

// A working host is offered to replace the one with its machine id only while
// that is offline, and connects again as that host.
func TestReplaceHost_Reinstalled(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	links := core.NewAgentLinkService()
	f.svc = New(Deps{DB: f.db, Links: links})
	f.approveHostA(t)
	f.enrollAs(t, "agent-new", "", storage.HostApprovalApproved)
	h := f.enrollAs(t, "agent-new", f.hostA.MachineID, storage.HostApprovalApproved)
	newLink := linkPair(t, links, "agent-new")

	target := HostTarget{Project: "A", HostID: h.ID}
	replace := &ReplaceHostRequest{HostTarget: target, ReplaceHostID: f.hostA.ID}
	seenAt := func(at time.Time) {
		t.Helper()
		if _, err := f.db.ExecContext(ctx, `UPDATE hosts SET last_seen_at = ? WHERE id = ?`, at.UTC(), f.hostA.ID); err != nil {
			t.Fatal(err)
		}
	}
	// Offered or not: the page tells whose machine id it is.
	offered := func() string {
		t.Helper()
		v, err := f.svc.GetHost.Do(ctx, f.callers["admin"], &GetHostRequest{HostTarget: target})
		if err != nil {
			t.Fatal(err)
		}
		if got := v.Row.MachineIDHolder(); got != f.hostA.ID {
			t.Fatalf("holder of the machine id = %q", got)
		}
		return v.Row.ConflictHostID
	}
	seenAt(time.Now())
	if got := offered(); got != "" {
		t.Fatalf("both online: offered %q", got)
	}
	if _, err := f.svc.ReplaceHost.Do(ctx, f.callers["admin"], replace); KindOf(err) != apierror.CodeConflict {
		t.Fatalf("replace an online host: %v", err)
	}
	seenAt(time.Now().Add(-2 * HostOnlineWindow))
	if got := offered(); got != f.hostA.ID {
		t.Fatalf("other offline: offered %q", got)
	}
	if _, err := f.svc.ReplaceHost.Do(ctx, f.callers["admin"], replace); err != nil {
		t.Fatal(err)
	}
	if !closedWithin(newLink, 2*time.Second) {
		t.Fatal("the new agent's link is still that of the deleted host")
	}
	if got, err := f.db.Hosts().GetByAgentID(ctx, "agent-new"); err != nil || got.ID != f.hostA.ID {
		t.Fatalf("host of the new agent = %+v, %v", got, err)
	}
}

package operations

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/enrollment"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/logfwd"
	"github.com/WangYihang/Platypus/internal/logingest"
	"github.com/WangYihang/Platypus/internal/pki"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

func agentCaller(agentID, project string) *Caller {
	return &Caller{Principal: authz.Principal{Agent: &authz.Agent{AgentID: agentID, ProjectID: project}}, Origin: OriginREST}
}

// accept_agent_link lets an agent in on its own host only, and applies
// the approval gate; users cannot call it at all.
func TestAcceptAgentLink(t *testing.T) {
	f := newFixtureOn(t, storagetest.OpenDB(t))
	ctx := context.Background()
	accept := func(c *Caller, project, agentID string) (*AgentLink, error) {
		return f.svc.AcceptAgentLink.Do(ctx, c, &AcceptAgentLinkRequest{Project: project, AgentID: agentID})
	}

	if err := f.db.Hosts().Approve(ctx, f.hostA.ID, "u-global-admin", "", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	l, err := accept(agentCaller("ag-web-a", "A"), "A", "ag-web-a")
	if err != nil || l.Welcome.Status != link.WelcomeOK {
		t.Fatalf("own approved host: %v, %+v", err, l)
	}
	// Not recorded: it waits, on a row an admin can approve.
	for range 2 {
		if l, err := accept(agentCaller("ag-new", "A"), "A", "ag-new"); err != nil || l.Welcome.Status != link.WelcomePending {
			t.Fatalf("unrecorded host: %v, %+v", err, l)
		}
	}
	unknown, err := f.db.Hosts().GetByAgentID(ctx, "ag-new")
	if err != nil || unknown.ProjectID != "A" || unknown.ApprovalStatus != storage.HostApprovalPending {
		t.Fatalf("row of the unrecorded host = %+v, %v", unknown, err)
	}
	if err := f.db.Hosts().Approve(ctx, unknown.ID, "u-global-admin", "", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if l, err := accept(agentCaller("ag-new", "A"), "A", "ag-new"); err != nil || l.Welcome.Status != link.WelcomeOK {
		t.Fatalf("after its approval: %v, %+v", err, l)
	}
	// A certificate of project B for an agent recorded in A.
	_, err = accept(agentCaller("ag-web-a", "B"), "B", "ag-web-a")
	if !Refused(err) || err.Error() != "certificate project does not match the host's project" {
		t.Fatalf("wrong project: %v", err)
	}
	// An agent naming another agent.
	if _, err := accept(agentCaller("ag-db-a", "A"), "A", "ag-web-a"); !Refused(err) {
		t.Fatalf("other agent: %v", err)
	}
	// Users, even admins, are not agents.
	if _, err := accept(f.callers["global-admin"], "A", "ag-web-a"); !Refused(err) {
		t.Fatalf("user: %v", err)
	}

	pending, err := f.db.Hosts().Upsert(ctx, &storage.HostIdentity{
		ProjectID: "A", Fingerprint: "fp-pend", Hostname: "pend", SeenAt: time.Now().UTC(),
		AgentID: "ag-pend", InitialApproval: storage.HostApprovalPending,
	})
	if err != nil {
		t.Fatal(err)
	}
	if l, err := accept(agentCaller("ag-pend", "A"), "A", "ag-pend"); err != nil || l.Welcome.Status != link.WelcomePending {
		t.Fatalf("pending: %v, %+v", err, l)
	}
	if err := f.db.Hosts().Reject(ctx, pending.ID, "u-global-admin", "no", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if l, err := accept(agentCaller("ag-pend", "A"), "A", "ag-pend"); err != nil || l.Welcome.Status != link.WelcomeRejected {
		t.Fatalf("rejected: %v, %+v", err, l)
	}
}

// Agents may do nothing but the agent actions.
func TestAgentCallerLimitedToAgentActions(t *testing.T) {
	f := newFixture(t)
	err := f.call("list_hosts", agentCaller("ag-web-a", "A"), f.hostA)
	if !Refused(err) || !strings.Contains(err.Error(), "agents may not") {
		t.Fatalf("agent listing hosts: %v", err)
	}
}

// The agent link serves STREAM_TYPE_LOG_FORWARD into the hub with the
// project's level; without a hub it refuses the stream in the shape
// agents read as "stop forwarding".
func TestAgentLink_LogForwardStream(t *testing.T) {
	f := newFixture(t)
	if err := f.db.Projects().SetLogForwardLevel(context.Background(), "A", "info"); err != nil {
		t.Fatal(err)
	}
	ag := authz.Agent{AgentID: "agent-1", ProjectID: "A"}
	hdr := &v2pb.StreamHeader{Type: v2pb.StreamType_STREAM_TYPE_LOG_FORWARD}
	noHub := &AgentLink{s: New(Deps{}), agent: ag}

	t.Run("no hub refuses", func(t *testing.T) {
		agent, srv := net.Pipe()
		go noHub.dispatchStream(context.Background(), hdr, srv)
		var ctl v2pb.LogForwardControl
		if err := link.ReadFrame(agent, &ctl); err != nil || ctl.GetRejectCode() != "unsupported_type" {
			t.Fatalf("control = %v, %v", &ctl, err)
		}
	})

	t.Run("hub serves at the project level", func(t *testing.T) {
		hub := logingest.New(logingest.Options{}, func(context.Context, logingest.Labels, *v2pb.LogRecord) {})
		l := &AgentLink{s: New(Deps{DB: f.db, AgentLinks: AgentLinkDeps{Logs: hub}}), agent: ag}
		agent, srv := net.Pipe()
		go l.dispatchStream(context.Background(), hdr, srv)
		var ctl v2pb.LogForwardControl
		if err := link.ReadFrame(agent, &ctl); err != nil {
			t.Fatal(err)
		}
		if got := logfwd.LevelFromConfig(ctl.GetConfig()); got != logfwd.LevelInfo {
			t.Fatalf("level %q, want the project's info", got)
		}
		_ = agent.Close()
	})

	t.Run("other agent streams still refused", func(t *testing.T) {
		agent, srv := net.Pipe()
		go noHub.dispatchStream(context.Background(), &v2pb.StreamHeader{Type: v2pb.StreamType_STREAM_TYPE_EVENT}, srv)
		var rej v2pb.StreamReject
		if err := link.ReadFrame(agent, &rej); err != nil || rej.GetCode() != "unsupported_type" {
			t.Fatalf("reject = %v, %v", &rej, err)
		}
	})
}

// Enrollment and the project PKI need hosts:enroll and projects:pki,
// held by project admins (and global admins); server settings need
// admin:settings. Agents may not call any of them.
func TestEnrollmentPKISettingsMatrix(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	checks := map[string]func(*Caller) error{
		"list_enrollment_tokens": func(c *Caller) error {
			return f.svc.ListEnrollmentTokens.Check(ctx, c, &ListIssuedRequest{Project: "A"})
		},
		"get_project_ca": func(c *Caller) error {
			return f.svc.GetCA.Check(ctx, c, &ProjectRequest{Project: "A"})
		},
		"list_settings": func(c *Caller) error {
			return f.svc.ListSettings.Check(ctx, c, &SettingsRequest{})
		},
		"get_usage_statistics": func(c *Caller) error {
			return f.svc.GetUsageStatistics.Check(ctx, c, &SettingsRequest{})
		},
	}
	want := map[string][]string{
		"viewer":       nil,
		"operator":     nil,
		"admin":        {"list_enrollment_tokens", "get_project_ca"},
		"global-admin": {"list_enrollment_tokens", "get_project_ca", "list_settings", "get_usage_statistics"},
		"non-member":   nil,
	}
	f.callers["agent"] = agentCaller("ag-web-a", "A")
	want["agent"] = nil
	for role, ok := range want {
		for name, check := range checks {
			err := check(f.callers[role])
			if got, exp := err == nil, slices.Contains(ok, name); got != exp {
				t.Errorf("%s %s: allowed=%v want %v (%v)", role, name, got, exp, err)
			}
		}
	}
}

// Without a row for its host an agent gets no certificate: the one
// issued is revoked. The next enrollment works.
func TestEnrollAgent_HostNotRecorded(t *testing.T) {
	t.Setenv(pki.KEKEnvVar, strings.Repeat("ab", 32))
	f := newFixtureOn(t, storagetest.OpenDB(t))
	ctx := context.Background()
	svc := New(Deps{DB: f.db, PKI: pki.New(f.db)})
	if _, err := svc.pki.EnsureCA(ctx, "A", "u-global-admin"); err != nil {
		t.Fatal(err)
	}
	// Makes storing a second host of the same name fail.
	if _, err := f.db.ExecContext(ctx, `CREATE UNIQUE INDEX test_one_name ON hosts(hostname, project_id)`); err != nil {
		t.Fatal(err)
	}
	enroll := func(agentID, hostname string) (*Enrolled, error) {
		_, key, _ := ed25519.GenerateKey(rand.Reader)
		der, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{}, key)
		if err != nil {
			t.Fatal(err)
		}
		return svc.EnrollAgent.Do(ctx, agentCaller(agentID, "A"), &EnrollAgentRequest{
			Redeemed: &enrollment.RedeemResult{AgentID: agentID, ProjectID: "A", AutoApprove: true},
			Enroll: &v2pb.EnrollRequest{
				Hostname: hostname, MachineId: "m-" + agentID,
				CsrPem: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: der}),
			},
		})
	}
	active := func() (agents []string) {
		certs, _, err := f.db.IssuedCerts().ListByProject(ctx, "A", true, time.Now(), storage.PageOpts{})
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range certs {
			agents = append(agents, c.AgentID)
		}
		return agents
	}
	if out, err := enroll("ag-1", f.hostA.Hostname); KindOf(err) != apierror.CodeInternal || out != nil {
		t.Fatalf("enrolled %+v, %v", out, err)
	}
	if got := active(); len(got) != 0 {
		t.Fatalf("active certificates of %v", got)
	}
	if out, err := enroll("ag-2", "other-name"); err != nil || out.Cert.CertPEM == "" {
		t.Fatalf("enrolled %+v, %v", out, err)
	}
	if got := active(); !slices.Equal(got, []string{"ag-2"}) {
		t.Fatalf("active certificates of %v", got)
	}
	if h, err := f.db.Hosts().GetByAgentID(ctx, "ag-2"); err != nil || h.ApprovalStatus != storage.HostApprovalApproved {
		t.Fatalf("host = %+v, %v", h, err)
	}
}

// Control characters in what the agent reports about its host are left
// out of its row.
func TestRefreshHost_CleansTexts(t *testing.T) {
	f := newFixtureOn(t, storagetest.OpenDB(t))
	links := fakeAgents(t, func(string, *v2pb.RpcRequest) *v2pb.RpcResponse {
		return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_SysInfo{SysInfo: &v2pb.SysInfoResponse{
			Hostname: "wéb\x00\x1b-1", ProductName: "Model X\x00\x00", NumCpu: 4,
			Gpus: []*v2pb.GPUInfo{{Vendor: "ACME\x00", Model: "G\n1"}},
		}}}
	}, f.hostA.AgentID)
	l := &AgentLink{s: New(Deps{DB: f.db, Links: links}), agent: authz.Agent{AgentID: f.hostA.AgentID, ProjectID: "A"}}
	h := l.refreshHost()
	if h == nil || h.ID != f.hostA.ID || h.Hostname != "wéb-1" || h.ProductName != "Model X" || h.GPUSummary != "ACME G1" || h.NumCPU != 4 {
		t.Fatalf("host = %+v", h)
	}
}

package operations

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/enrollment"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/pki"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// What agents do (#441 batch 5b). The caller is the agent itself
// (authz.Agent), authenticated by internal/authn: by the enrollment
// token it redeemed (enroll_agent) or the certificate it proved in the
// link handshake (accept_agent_link). Each acts on its own project and
// host only.

// ApprovalPolicy says whether hosts must wait for an admin's approval
// after enrolling (the "require approval" setting).
type ApprovalPolicy interface {
	EnrollmentRequireApproval() bool
}

// EnrollAgentRequest is an agent that just redeemed its enrollment
// token asking for its certificate.
type EnrollAgentRequest struct {
	Redeemed *enrollment.RedeemResult
	Enroll   *v2pb.EnrollRequest
}

func (r *EnrollAgentRequest) scope() Scope {
	return Scope{Project: r.Redeemed.ProjectID, OwnAgent: r.Redeemed.AgentID}
}

// Enrolled is the enrolled agent's certificate.
type Enrolled struct {
	Cert *pki.IssueResult
}

func (s *Service) registerAgents() {
	s.EnrollAgent = define(s, Spec{
		Name: "enroll_agent", Action: authz.AgentEnroll, SideEffect: Additive,
		Audit: &AuditSpec{Category: storage.CategoryAgent, Action: "agent.enroll"},
	}, s.enrollAgent)
	s.AcceptAgentLink = define(s, Spec{Name: "accept_agent_link", Action: authz.AgentLink}, s.acceptAgentLink)
}

// enrollAgent issues the agent's certificate from its CSR and records
// its host. The token is used already; the caller gives it back when
// this fails, and a retry gets a new agent id.
func (s *Service) enrollAgent(ctx context.Context, c *Call, req *EnrollAgentRequest) (*Enrolled, error) {
	svc, err := s.needPKI()
	if err != nil {
		return nil, err
	}
	red := req.Redeemed
	c.setTarget("agent", red.AgentID, req.Enroll.GetHostname())
	issued, err := svc.IssueAgentLeafFromCSR(ctx, pki.CSRInput{
		ProjectID: red.ProjectID, AgentID: red.AgentID, CSRPEM: req.Enroll.CsrPem, Reason: "enroll",
	})
	if err != nil {
		log.Error("enroll: IssueAgentLeafFromCSR: agent=%s project=%s err=%v", red.AgentID, red.ProjectID, err)
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "enroll: issue cert: " + err.Error(), Err: err}
	}
	// The hosts row lets the web UI show the machine before its first
	// link. Best effort: the link's own refresh catches up.
	if s.db != nil {
		if err := UpsertEnrolledHost(ctx, s.db, red, req.Enroll, s.initialApproval(red)); err != nil {
			log.Warn("enroll: host upsert failed: agent=%s err=%v", red.AgentID, err)
		}
	}
	return &Enrolled{Cert: issued}, nil
}

// initialApproval: an auto-approving token, or approval not required,
// enrolls the host approved; otherwise (the safe default) pending.
func (s *Service) initialApproval(red *enrollment.RedeemResult) storage.HostApprovalStatus {
	if red.AutoApprove {
		return storage.HostApprovalApproved
	}
	if s.agentLinks.Approval != nil && !s.agentLinks.Approval.EnrollmentRequireApproval() {
		return storage.HostApprovalApproved
	}
	return storage.HostApprovalPending
}

// AgentSupportFromProto converts the wire advertisement of what an
// agent can run (#406). nil (an agent built before it) stays nil,
// which plugincompat treats as legacy.
func AgentSupportFromProto(p *v2pb.AgentSupport) *plugincompat.Advertisement {
	if p == nil {
		return nil
	}
	return &plugincompat.Advertisement{
		HostFunctions: append([]string{}, p.GetHostFunctions()...),
		Features:      append([]string{}, p.GetFeatures()...),
	}
}

// UpsertEnrolledHost records the host of an agent that just enrolled.
// The agent reports a platform machine id or a "fp-…" fallback
// fingerprint (internal/agent/machine_id.go); the prefix tells them
// apart. Either is only the agent's claim: a host already bound to
// another agent is never re-bound by it. The agent gets a pending row
// of its own marked as conflicting with that host instead, whatever
// approval its token carries, and an admin decides (approve as a new
// host, or replace_host).
//
// The token's binding machine id (enrollment.Service.Redeem) is
// checked against the same claim, so it is no security boundary
// either: it keeps an honest agent from redeeming a token meant for
// another machine.
func UpsertEnrolledHost(ctx context.Context, db *storage.DB, red *enrollment.RedeemResult, req *v2pb.EnrollRequest, approval storage.HostApprovalStatus) error {
	host, err := db.Hosts().Upsert(ctx, enrolledHostIdentity(red, req, approval))
	if err != nil {
		return err
	}
	logConflict("enroll", red.ProjectID, host)
	// Absent on agents built before #406: stored NULL = legacy, until
	// the first link's refresh.
	if host.AgentID != "" {
		if err := db.Hosts().SetAgentSupport(ctx, host.AgentID, AgentSupportFromProto(req.GetAgentSupport())); err != nil {
			return fmt.Errorf("set agent support: %w", err)
		}
	}
	// The operator's system-plugin baseline, for the link's reconciler;
	// none (a token minted without the install flow) means the default
	// bundled plugins.
	if len(red.PluginSpecs) > 0 {
		if err := db.Hosts().SetPluginSpecs(ctx, host.ID, red.PluginSpecs); err != nil {
			return fmt.Errorf("set plugin specs: %w", err)
		}
	}
	return nil
}

func enrolledHostIdentity(red *enrollment.RedeemResult, req *v2pb.EnrollRequest, approval storage.HostApprovalStatus) *storage.HostIdentity {
	reported := req.GetMachineId()
	machineID, fingerprint := reported, reported
	if strings.HasPrefix(reported, "fp-") {
		machineID = "" // fallback: no stable platform id
	}
	if fingerprint == "" {
		fingerprint = "fp-agent-" + red.AgentID
	}
	return &storage.HostIdentity{
		ProjectID: red.ProjectID, MachineID: machineID, Fingerprint: fingerprint,
		Hostname: req.GetHostname(), OS: coalesce(req.GetOs(), req.GetPlatform()),
		SeenAt: time.Now().UTC(), AgentID: red.AgentID, Arch: req.GetArch(),
		Platform: req.GetPlatform(), PlatformFamily: req.GetPlatformFamily(),
		PlatformVersion: req.GetPlatformVersion(), KernelVersion: req.GetKernelVersion(),
		CPUModel: req.GetCpuModel(), NumCPU: int(req.GetNumCpu()), MemTotalBytes: int64(req.GetMemTotal()),
		CurrentUser: req.GetCurrentUser(), Timezone: req.GetTimezone(),
		PrimaryIP: req.GetPrimaryIp(), PrimaryMAC: req.GetPrimaryMac(), BootTimeUnix: int64(req.GetBootTimeUnix()),
		BuildVersion: req.GetBuildVersion(), BuildCommit: req.GetBuildCommit(), BuildDate: req.GetBuildDate(),
		ProtocolVersion: req.GetProtocolVersion(), MachineType: req.GetMachineType(), ChassisType: req.GetChassisType(),
		ProductVendor: req.GetProductVendor(), ProductName: req.GetProductName(),
		BIOSVendor: req.GetBiosVendor(), BIOSVersion: req.GetBiosVersion(),
		InitialApproval: approval,
	}
}

// logConflict notes an agent recorded on a row conflicting with
// another agent's host.
func logConflict(where, projectID string, host *storage.Host) {
	if host.ConflictHostID == "" {
		return
	}
	log.L.Warn("hosts.identity_conflict", "where", where, "project_id", projectID, "agent_id", host.AgentID,
		"host_id", host.ID, "conflict_host_id", host.ConflictHostID, "conflict_field", host.ConflictField)
}

func coalesce(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// AcceptAgentLinkRequest is an agent whose link handshake and
// certificate checked out asking to be let in.
type AcceptAgentLinkRequest struct {
	Project string
	AgentID string
	// Cert is the DER certificate the agent proved in the handshake.
	// The link keeps it: revocation tracking and renewal act on it.
	Cert []byte
}

func (r *AcceptAgentLinkRequest) scope() Scope {
	return Scope{Project: r.Project, OwnAgent: r.AgentID}
}

// acceptAgentLink applies the approval gate: the certificate proves
// the agent enrolled, but a leaked token can clear that bar, so the
// host must have been approved. A host not recorded yet is let in (its
// enrollment's upsert is still settling; the link's refresh records
// it).
func (s *Service) acceptAgentLink(_ context.Context, c *Call, req *AcceptAgentLinkRequest) (*AgentLink, error) {
	l := &AgentLink{
		s: s, agent: authz.Agent{AgentID: req.AgentID, ProjectID: req.Project},
		caller: c.Caller, cert: req.Cert, Welcome: link.Welcome{Status: link.WelcomeOK},
	}
	if c.Host == nil {
		return l, nil
	}
	switch c.Host.ApprovalStatus {
	case storage.HostApprovalRejected:
		l.Welcome = link.Welcome{Status: link.WelcomeRejected, Message: "enrollment rejected by administrator"}
	case storage.HostApprovalPending:
		l.Welcome = link.Welcome{Status: link.WelcomePending, Message: "awaiting admin approval; retry later"}
	}
	return l, nil
}

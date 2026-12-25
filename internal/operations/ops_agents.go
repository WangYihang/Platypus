package operations

import (
	"cmp"
	"context"
	"encoding/pem"
	"strconv"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authn"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/enrollment"
	"github.com/WangYihang/Platypus/internal/hardwareid"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/pki"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// What agents do. The caller is the agent itself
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
		Name: "enroll_agent", Action: authz.AgentEnroll, Reach: ReachNoHosts, SideEffect: Additive,
		Audit: &AuditSpec{Category: storage.CategoryAgent, Action: "agent.enroll"},
	}, s.enrollAgent)
	s.AcceptAgentLink = define(s, Spec{Name: "accept_agent_link", Action: authz.AgentLink, Reach: ReachNoHosts}, s.acceptAgentLink)
}

// enrollAgent issues the agent's certificate from its CSR and records
// its host; without the host's row there is no certificate. The token is
// used already; the caller gives it back when this fails, and a retry gets
// a new agent id.
func (s *Service) enrollAgent(ctx context.Context, c *Call, req *EnrollAgentRequest) (*Enrolled, error) {
	svc, err := s.needPKI()
	if err != nil {
		return nil, err
	}
	red := req.Redeemed
	c.setTarget("agent", red.AgentID, req.Enroll.GetHostname())
	if red.Repeated() {
		c.skipAudit() // the first one is in the log
		return s.enrolledBefore(ctx, req)
	}
	issued, err := svc.IssueAgentLeafFromCSR(ctx, pki.CSRInput{
		ProjectID: red.ProjectID, AgentID: red.AgentID, CSRPEM: req.Enroll.CsrPem, Reason: "enroll",
	})
	if err != nil {
		log.Error("enroll: IssueAgentLeafFromCSR: agent=%s project=%s err=%v", red.AgentID, red.ProjectID, err)
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "enroll: issue cert", Err: err}
	}
	// The host's row carries the approval, and lets the web UI show the
	// machine before its first link.
	if s.db != nil {
		if err := UpsertEnrolledHost(ctx, s.db, red, req.Enroll, s.initialApproval(red)); err != nil {
			log.Error("enroll: host upsert failed: agent=%s project=%s err=%v", red.AgentID, red.ProjectID, err)
			s.withdrawCert(ctx, red, issued.Serial)
			return nil, &Error{Kind: apierror.CodeInternal, Msg: "enroll: the host could not be recorded", Err: err}
		}
	}
	return &Enrolled{Cert: issued}, nil
}

// withdrawCert revokes a certificate that is not handed out after all.
func (s *Service) withdrawCert(ctx context.Context, red *enrollment.RedeemResult, serial int64) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	err := s.db.IssuedCerts().Revoke(ctx, red.ProjectID, serial, "", "enrollment failed", time.Now().UTC())
	if err != nil {
		log.Warn("enroll: revoke cert of a failed enrollment: agent=%s serial=%d err=%v", red.AgentID, serial, err)
	}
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
// agent can run. nil (an agent built before it) stays nil,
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

// UpsertEnrolledHost records the host of an agent that just enrolled, by its
// machine id or, with the prefix "fp-", its fingerprint. Both are only claims:
// they never bind a host that has another agent. The newcomer then gets a
// pending row marked as conflicting, and an admin decides. For the same reason
// the machine id a token is bound to is no security boundary, only a guard
// against mistakes.
//
// The error is that of the row. What is stored on it afterwards has a default
// or is made up for later, so a failure there is only logged.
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
			log.Warn("enroll: store agent support failed: agent=%s err=%v", red.AgentID, err)
		}
	}
	// The operator's system-plugin baseline, for the link's reconciler;
	// none (a token minted without the install flow) means the default
	// bundled plugins.
	if len(red.PluginSpecs) > 0 {
		if err := db.Hosts().SetPluginSpecs(ctx, host.ID, red.PluginSpecs); err != nil {
			log.Warn("enroll: store plugin specs failed: agent=%s err=%v", red.AgentID, err)
		}
	}
	if red.Join != nil {
		setJoinTags(ctx, db, red, host.ID)
	}
	return nil
}

// reportedHardware is what counts of m, and why nothing does. An older agent
// reports no m: then both are empty.
func reportedHardware(m *v2pb.MachineHardware) (values hardwareid.Values, missing string) {
	values = hardwareid.Clean(m.GetUuid(), m.GetSerial(), m.GetVendor(), m.GetModel(), m.GetVirtual())
	if m != nil && values.UUID == "" && values.Serial == "" {
		// The agent gives no reason for values that do not count, such as "Default string".
		missing = cmp.Or(m.GetMissing(), "none")
	}
	return values, missing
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
	hardware, missing := reportedHardware(req.GetHardware())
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
		Hardware:        hardware, HardwareMissing: missing,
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
	// Relay is what the agent said in the handshake, nil if it says nothing.
	Relay *link.HelloRelay
	// Addresses: the agent takes the addresses of the server.
	Addresses bool
}

func (r *AcceptAgentLinkRequest) scope() Scope {
	return Scope{Project: r.Project, OwnAgent: r.AgentID}
}

// acceptAgentLink applies the approval gate: the certificate proves
// the agent enrolled, but a leaked token can clear that bar, so the
// host must have been approved. Enrollment records the host before it
// hands out the certificate; an agent without a row gets a pending one
// here, so an admin sees it.
func (s *Service) acceptAgentLink(ctx context.Context, c *Call, req *AcceptAgentLinkRequest) (*AgentLink, error) {
	l := &AgentLink{
		s: s, agent: authz.Agent{AgentID: req.AgentID, ProjectID: req.Project},
		caller: c.Caller, cert: req.Cert, relay: req.Relay, addresses: req.Addresses, Welcome: link.Welcome{Status: link.WelcomeOK},
	}
	if s.db == nil {
		return l, nil
	}
	status := storage.HostApprovalPending
	if c.Host != nil {
		status = c.Host.ApprovalStatus
	} else {
		s.recordUnknownHost(ctx, l.agent)
	}
	switch status {
	case storage.HostApprovalRejected:
		l.Welcome = link.Welcome{Status: link.WelcomeRejected, Message: "enrollment rejected by administrator"}
	case storage.HostApprovalPending:
		l.Welcome = link.Welcome{Status: link.WelcomePending, Message: "awaiting admin approval; retry later"}
	default:
		if err := s.recordForgottenCert(ctx, c.Caller, l); err != nil {
			log.L.Warn("link.cert_not_recorded", "agent_id", req.AgentID, "project_id", req.Project, "error", err.Error())
		}
	}
	return l, nil
}

// recordForgottenCert records the certificate of l when only an older one of
// the same key let it in (authn.KnownCert), so that it can be listed, revoked
// and renewed like any other.
func (s *Service) recordForgottenCert(ctx context.Context, caller *Caller, l *AgentLink) error {
	leaf, key, err := linkCert(l.cert)
	if err != nil {
		return err
	}
	serial := leaf.SerialNumber.Int64()
	known, err := authn.KnownCert(ctx, s.db, l.agent, serial, key)
	if err != nil || known.Serial == serial {
		return err
	}
	recorded, err := s.db.IssuedCerts().RecordRenewed(ctx, known, &storage.IssuedCert{
		Serial: serial, ProjectID: l.agent.ProjectID, AgentID: l.agent.AgentID,
		CertPEM:   string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: l.cert})),
		PubKeyPEM: key, IssuedAt: leaf.NotBefore, NotBefore: leaf.NotBefore, NotAfter: leaf.NotAfter,
		IssuedReason: "rotation",
	})
	if err != nil || !recorded {
		return err
	}
	target := l.agent.ProjectID + "/" + strconv.FormatInt(serial, 10)
	in := activity.Input{
		ProjectID: &l.agent.ProjectID, Category: storage.CategoryAgent, Action: "cert.record",
		TargetType: "issued_cert", TargetID: target, TargetLabel: target, Outcome: storage.OutcomeSuccess,
		Meta: map[string]any{"serial": serial, "known_serial": known.Serial},
	}
	setActor(&in, caller)
	activity.RecordWithContext(ctx, in)
	return nil
}

// recordUnknownHost gives an agent whose host is not recorded a pending
// row under its agent id. The refresh after its approval fills in the
// rest.
func (s *Service) recordUnknownHost(ctx context.Context, ag authz.Agent) {
	_, err := s.db.Hosts().Upsert(ctx, &storage.HostIdentity{
		ProjectID: ag.ProjectID, AgentID: ag.AgentID, Hostname: ag.AgentID, Fingerprint: "fp-agent-" + ag.AgentID,
		SeenAt: time.Now().UTC(), InitialApproval: storage.HostApprovalPending,
	})
	log.L.Warn("link.host_not_recorded", "agent_id", ag.AgentID, "project_id", ag.ProjectID, "recorded_pending", err == nil)
	if err != nil {
		log.Warn("agent link: record host failed: agent=%s err=%v", ag.AgentID, err)
	}
}

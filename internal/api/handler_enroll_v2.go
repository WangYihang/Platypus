package api

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/authn"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/enrollment"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/pki"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// EnrollV2Handler implements POST /api/v1/agents/enroll: an agent redeems an
// enrollment token for a client certificate, its identity from then on.
//
// Request and response are one Noise NK round trip (link.OpenEnrollRequest),
// so a proxy that ends TLS can neither read the token nor forge the answer.
//
// The handler redeems the token (authn.RedeemEnrollmentToken) and then calls
// enroll_agent as that agent. After a failure behind that point the agent
// needs a new token, and gets a new id.
type EnrollV2Handler struct {
	enroll *enrollment.Service
	pki    *pki.Service
	// keys resolves the server's Noise static keys; allowHost
	// restricts the hostname bound into the request (nil = any).
	keys      link.KeyResolver
	allowHost func(string) bool
	// db is optional; when set, enrolling records a hosts row so the
	// Web UI has something to render even before the agent opens its
	// first link.
	db *storage.DB
	// approvalPolicy decides whether a freshly-enrolled host enrolls
	// straight to `approved` or has to wait for an admin click. Nil
	// means "always require approval unless the PAT carried
	// auto_approve" — this is the safer default for tests.
	approvalPolicy ApprovalPolicy
	settings       *settings.Registry
	ownHost        func(string) bool
	ops            *operations.Service
}

// ApprovalPolicy is the abstraction the v2 enroll handler consults to
// decide whether the global "require admin approval" toggle is on.
// Production wires this to settings.Registry.EnrollmentRequireApproval;
// tests can substitute a constant.
type ApprovalPolicy = operations.ApprovalPolicy

// maxEnrollRequestBytes caps the request body: a preamble plus one
// Noise message. Anything larger is either a buggy client or a
// malicious one trying to DoS the parser.
const maxEnrollRequestBytes = 64*1024 + 512

func NewEnrollV2Handler(enroll *enrollment.Service, pkiSvc *pki.Service, keys link.KeyResolver) *EnrollV2Handler {
	h := &EnrollV2Handler{enroll: enroll, pki: pkiSvc, keys: keys}
	h.ops = h.newOps()
	return h
}

// newOps builds the operations with the handler's current settings.
func (h *EnrollV2Handler) newOps() *operations.Service {
	return operations.New(operations.Deps{
		DB: h.db, Enrollment: h.enroll, PKI: h.pki,
		AgentLinks: operations.AgentLinkDeps{Approval: h.approvalPolicy},
		Settings:   h.settings, OwnHost: h.ownHost,
	})
}

// WithAllowedHosts restricts the server hostnames agents may bind into
// the sealed request.
func (h *EnrollV2Handler) WithAllowedHosts(allow func(string) bool) *EnrollV2Handler {
	h.allowHost = allow
	return h
}

// WithSettings tells the addresses of the server and its own names, for hosts
// that join with a key.
func (h *EnrollV2Handler) WithSettings(reg *settings.Registry, own func(string) bool) *EnrollV2Handler {
	h.settings, h.ownHost = reg, own
	h.ops = h.newOps()
	return h
}

// WithDB attaches a storage handle so enrolling records a hosts row.
// Idempotent; passing nil disables it (tests that don't care about
// hosts just skip calling it).
func (h *EnrollV2Handler) WithDB(db *storage.DB) *EnrollV2Handler {
	h.db = db
	h.ops = h.newOps()
	return h
}

// WithApprovalPolicy attaches the live policy provider for the
// "require admin approval" toggle. Idempotent; nil restores the
// strict default (always require approval unless the PAT was
// auto-approved). Wired in main.go to settings.Registry.
func (h *EnrollV2Handler) WithApprovalPolicy(p ApprovalPolicy) *EnrollV2Handler {
	h.approvalPolicy = p
	h.ops = h.newOps()
	return h
}

// enrollError is a refusal with its HTTP status. Refusals travel in
// clear text: they carry nothing secret, and an attacker who could
// forge one could equally drop the request.
type enrollError struct {
	status int
	msg    string
}

func enrollFail(status int, format string, args ...any) *enrollError {
	return &enrollError{status: status, msg: fmt.Sprintf(format, args...)}
}

// Enroll opens a v2pb.EnrollRequest and seals a v2pb.EnrollResponse. An error
// is plain text:
//
//	400 malformed or unopenable request, or bad CSR
//	401 token rejected (malformed / revoked / exhausted / expired)
//	403 hostname not served by this server
//	421 request sealed to a server key this server does not hold
//	500 no certificate, or the host could not be recorded (the use of
//	    the token is given back)
//	503 PKI not configured on this server, or its key cannot be read now
func (h *EnrollV2Handler) Enroll(c *gin.Context) {
	if h.pki == nil {
		c.String(http.StatusServiceUnavailable, "enroll: PKI not configured on this server")
		return
	}
	req, sealer, ferr := h.openRequest(c)
	if ferr != nil {
		c.String(ferr.status, "%s", ferr.msg)
		return
	}
	resp, ferr := h.enrollRequest(c, req)
	if ferr != nil {
		c.String(ferr.status, "%s", ferr.msg)
		return
	}
	out, err := proto.Marshal(resp)
	if err != nil {
		c.String(http.StatusInternalServerError, "enroll: marshal response: %s", err)
		return
	}
	sealed, err := sealer.Seal(out)
	if err != nil {
		c.String(http.StatusInternalServerError, "enroll: seal response: %s", err)
		return
	}
	c.Data(http.StatusOK, link.ContentTypeEnroll, sealed)
}

// openRequest reads, decrypts and parses the request body.
func (h *EnrollV2Handler) openRequest(c *gin.Context) (*v2pb.EnrollRequest, *link.EnrollSealer, *enrollError) {
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, maxEnrollRequestBytes+1))
	if err != nil {
		return nil, nil, enrollFail(http.StatusBadRequest, "enroll: read body: %s", err)
	}
	if len(body) > maxEnrollRequestBytes {
		return nil, nil, enrollFail(http.StatusRequestEntityTooLarge, "enroll: request exceeds %d bytes", maxEnrollRequestBytes)
	}
	payload, sealer, err := link.OpenEnrollRequest(body, link.ServerConfig{Keys: h.keys, AllowHost: h.allowHost})
	switch {
	case errors.Is(err, link.ErrHostNotAllowed):
		return nil, nil, enrollFail(http.StatusForbidden, "enroll: %s", err)
	case errors.Is(err, link.ErrUnknownServerKey):
		return nil, nil, enrollFail(http.StatusMisdirectedRequest, "enroll: %s (the install command pins another server's key)", err)
	case errors.Is(err, link.ErrKeyNotRead):
		return nil, nil, enrollFail(http.StatusServiceUnavailable, "enroll: %s", err)
	case err != nil:
		return nil, nil, enrollFail(http.StatusBadRequest, "enroll: open request: %s", err)
	}
	var req v2pb.EnrollRequest
	if err := proto.Unmarshal(payload, &req); err != nil {
		return nil, nil, enrollFail(http.StatusBadRequest, "enroll: parse request: %s", err)
	}
	operations.CleanReported(&req)
	return &req, sealer, nil
}

// enrollRequest authenticates the agent by its PAT and enrolls it.
func (h *EnrollV2Handler) enrollRequest(c *gin.Context, req *v2pb.EnrollRequest) (*v2pb.EnrollResponse, *enrollError) {
	if req.Pat == "" {
		return nil, enrollFail(http.StatusUnauthorized, "enroll: PAT required")
	}
	if len(req.CsrPem) == 0 {
		return nil, enrollFail(http.StatusBadRequest, "enroll: csr_pem required")
	}
	key, err := pki.CSRKey(req.CsrPem)
	if err != nil {
		return nil, enrollFail(http.StatusBadRequest, "enroll: %s", err)
	}
	// AgentPubKey stays empty: the certificate is issued from the CSR
	// (enroll_agent), so the leaf carries the URI SAN bindings and the
	// CSR signature is verified.
	rctx := enrollment.RedeemContext{
		ClientIP: c.ClientIP(), MachineID: cmp.Or(req.TokenMachineId, req.MachineId), Hostname: req.Hostname, KeyHash: storage.JoinKeyHash(key),
	}
	agent, redeemed, err := authn.RedeemEnrollmentToken(c.Request.Context(), h.enroll, req.Pat, rctx)
	switch {
	case errors.Is(err, authn.ErrEnrollmentRejected) && redeemed.Join != nil:
		return nil, enrollFail(http.StatusUnauthorized, "%s", joinRefusal(redeemed.Outcome, c.ClientIP()))
	case errors.Is(err, authn.ErrEnrollmentRejected):
		return nil, enrollFail(http.StatusUnauthorized, "enroll: PAT rejected: %s", rejection(redeemed.Outcome, rctx.MachineID))
	case err != nil:
		log.L.Error("enroll: redeem PAT", "error", err.Error())
		return nil, enrollFail(http.StatusInternalServerError, "enroll: redeem PAT")
	}
	caller := &operations.Caller{
		Agent:     &agent,
		Origin:    operations.OriginREST,
		IP:        c.ClientIP(),
		UserAgent: c.Request.UserAgent(),
		RequestID: c.GetString("request_id"),
	}
	out, err := h.ops.EnrollAgent.Do(c.Request.Context(), caller, &operations.EnrollAgentRequest{Redeemed: redeemed, Enroll: req})
	if err != nil {
		if redeemed.Repeated() { // nothing was used
			return nil, enrollFail(operations.HTTPStatus(err), "%s", err.Error())
		}
		// Also when the agent has gone meanwhile.
		if err := h.enroll.GiveBackToken(context.WithoutCancel(c.Request.Context()), redeemed); err != nil {
			log.Warn("enroll: give back token: agent=%s err=%v", redeemed.AgentID, err)
		}
		return nil, enrollFail(operations.HTTPStatus(err), "%s", err.Error())
	}
	resp := &v2pb.EnrollResponse{
		CertPem:         []byte(out.Cert.CertPEM),
		CaPem:           []byte(out.Cert.CAPem),
		AgentId:         redeemed.AgentID,
		ProjectId:       redeemed.ProjectID,
		CertExpiresUnix: out.Cert.NotAfter.Unix(),
	}
	if redeemed.Join != nil {
		resp.ServerEndpoint, resp.TlsCaPem = h.ops.AddressNow(c.Request.Context(), redeemed.Join.ServerEndpoint), core.InstallTLSCA()
	}
	return resp, nil
}

// joinRefusal says why a join key was refused, to a person at the new host.
func joinRefusal(outcome, ip string) string {
	switch storage.EnrollmentTokenOutcome(outcome) {
	case storage.EnrollmentOutcomeRevoked:
		return "the join key was revoked"
	case storage.EnrollmentOutcomeExpired:
		return "the join key has expired"
	case storage.EnrollmentOutcomeMaxUsesReached:
		return "the join key was used for as many hosts as it allows"
	case storage.EnrollmentOutcomeJoinOff:
		return "joining with a key is switched off in the project"
	case storage.EnrollmentOutcomeNetworkNotAllowed:
		return "the join key does not allow hosts from " + ip
	case storage.EnrollmentOutcomeRepeated:
		return "this request is too old to be answered again"
	default:
		return "the join key is not valid"
	}
}

// rejection says why a token was refused. Agents print it as it is.
func rejection(outcome, machineID string) string {
	switch {
	case outcome != string(storage.EnrollmentOutcomeBindingMachineMismatch):
		return outcome
	case machineID == "":
		return "this token is restricted to one machine, and the agent did not send a machine id. " +
			"Use a newer agent, or a token without the restriction; a host without /etc/machine-id has no id to send"
	default:
		return fmt.Sprintf("this token is restricted to another machine; the machine id of this one is %s", machineID)
	}
}

// RegisterV2AgentEnrollRoute wires the enroll endpoint. No auth
// middleware — the PAT inside the sealed request body IS the
// credential.
func RegisterV2AgentEnrollRoute(engine *gin.Engine, h *EnrollV2Handler) {
	engine.POST("/api/v1/agents/enroll", h.Enroll)
}

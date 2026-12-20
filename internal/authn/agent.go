package authn

import (
	"context"
	"crypto/ed25519"
	"crypto/subtle"
	"crypto/x509"
	"errors"
	"fmt"
	"strings"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/enrollment"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Agents authenticate in two ways (#441 batch 5b): enrolling, with an
// enrollment token that assigns their agent id, and on every link,
// with the certificate enrollment issued them, proved inside the Noise
// handshake (#426). Either way the result is an authz.Agent: a caller
// of its own kind, never a user.

// ErrAgentDenied marks a certificate that is the agent's fault (the
// link answers it with WelcomeDenied), as opposed to a server failure.
var ErrAgentDenied = errors.New("agent link denied")

func denyf(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrAgentDenied, fmt.Sprintf(format, args...))
}

// AgentVerifier checks the certificate an agent presents in the link
// handshake.
type AgentVerifier struct {
	projectCA ProjectCAFunc
	// db, when set, requires the certificate to be one this server
	// issued and has not revoked. Nil skips that check (handshake-only
	// tests).
	db *storage.DB
}

// NewAgentVerifier verifies against projectCA, and with db against
// the issued-certificate records.
func NewAgentVerifier(projectCA ProjectCAFunc, db *storage.DB) *AgentVerifier {
	return &AgentVerifier{projectCA: projectCA, db: db}
}

// Verify authenticates the agent holding the handshake key static with
// the DER certificate cert: chain to its project's CA (and only that
// project's), client-auth usage, key equal to the handshake key, and
// issued here and not revoked. The agent is returned as far as it
// could be read, for logging, also with an error.
func (v *AgentVerifier) Verify(ctx context.Context, cert, static []byte) (authz.Agent, error) {
	leaf, err := x509.ParseCertificate(cert)
	if err != nil {
		return authz.Agent{}, denyf("parse certificate: %v", err)
	}
	agentID, projectID, err := ParseAgentSANs(leaf)
	if err != nil {
		return authz.Agent{}, denyf("%v", err)
	}
	ag := authz.Agent{AgentID: agentID, ProjectID: projectID}
	if err := v.verifyChain(ctx, projectID, leaf, x509.ExtKeyUsageClientAuth); err != nil {
		return ag, err
	}
	if err := matchHandshakeKey(leaf, static); err != nil {
		return ag, err
	}
	return ag, v.checkIssued(ctx, projectID, leaf)
}

// VerifyMeshPeer authenticates the certificate of a mesh peer of
// project projectID: it must name that project, chain to that
// project's CA (not any project's), and be issued here and not
// revoked. The mesh transport has already checked the key usage for
// its direction and that the peer holds the key.
func (v *AgentVerifier) VerifyMeshPeer(ctx context.Context, projectID string, leaf *x509.Certificate) error {
	_, certProject, err := ParseAgentSANs(leaf)
	if err != nil {
		return denyf("%v", err)
	}
	if certProject != projectID {
		return denyf("certificate is for project %q, not %q", certProject, projectID)
	}
	if err := v.verifyChain(ctx, projectID, leaf, x509.ExtKeyUsageAny); err != nil {
		return err
	}
	return v.checkIssued(ctx, projectID, leaf)
}

// verifyChain requires leaf to chain to projectID's CA for usage.
func (v *AgentVerifier) verifyChain(ctx context.Context, projectID string, leaf *x509.Certificate, usage x509.ExtKeyUsage) error {
	pool, err := v.projectCA(ctx, projectID)
	if errors.Is(err, storage.ErrNotFound) {
		return denyf("unknown project %q", projectID)
	}
	if err != nil {
		return fmt.Errorf("load project CA: %w", err)
	}
	if _, err := leaf.Verify(x509.VerifyOptions{
		Roots:     pool,
		KeyUsages: []x509.ExtKeyUsage{usage},
	}); err != nil {
		return denyf("certificate verification failed: %v", err)
	}
	return nil
}

// matchHandshakeKey requires the certificate's Ed25519 key to be the
// key the agent proved in the handshake: otherwise anyone holding a
// copy of a (public) certificate could present it.
func matchHandshakeKey(leaf *x509.Certificate, static []byte) error {
	pub, ok := leaf.PublicKey.(ed25519.PublicKey)
	if !ok {
		return denyf("certificate key is %T, want Ed25519", leaf.PublicKey)
	}
	want, err := link.X25519FromEd25519Public(pub)
	if err != nil {
		return denyf("%v", err)
	}
	if subtle.ConstantTimeCompare(want, static) != 1 {
		return denyf("certificate key does not match the handshake key")
	}
	return nil
}

// checkIssued requires the certificate to be one this server issued
// and has not revoked.
func (v *AgentVerifier) checkIssued(ctx context.Context, projectID string, leaf *x509.Certificate) error {
	if v.db == nil {
		return nil
	}
	if !leaf.SerialNumber.IsInt64() {
		return denyf("certificate serial out of range")
	}
	row, err := v.db.IssuedCerts().Get(ctx, projectID, leaf.SerialNumber.Int64())
	if errors.Is(err, storage.ErrNotFound) {
		return denyf("certificate serial %s was not issued by this server", leaf.SerialNumber)
	}
	if err != nil {
		return fmt.Errorf("look up issued certificate: %w", err)
	}
	if row.RevokedAt != nil {
		return denyf("certificate serial %s is revoked", leaf.SerialNumber)
	}
	return nil
}

// ParseAgentSANs returns the agent and project ids an agent
// certificate names in its URI SANs: platypus://agent/<id> and
// platypus://project/<id>, as pki.IssueAgentLeafFromCSR writes them.
func ParseAgentSANs(leaf *x509.Certificate) (agentID, projectID string, err error) {
	for _, u := range leaf.URIs {
		if u.Scheme != "platypus" {
			continue
		}
		switch u.Host {
		case "agent":
			agentID = strings.TrimPrefix(u.Path, "/")
		case "project":
			projectID = strings.TrimPrefix(u.Path, "/")
		}
	}
	if agentID == "" {
		return "", "", errors.New("client cert missing platypus://agent/<id> URI SAN")
	}
	if projectID == "" {
		return "", "", errors.New("client cert missing platypus://project/<id> URI SAN")
	}
	return agentID, projectID, nil
}

// ErrEnrollmentRejected is an enrollment token that did not redeem.
var ErrEnrollmentRejected = errors.New("enrollment token rejected")

// RedeemEnrollmentToken authenticates an enrolling agent by its
// enrollment token: redeeming it (one use, recorded by the enrollment
// service) assigns the agent its id in the token's project. A token
// that does not redeem ("malformed", "unknown", "revoked",
// "exhausted", "expired", "machine_mismatch") is ErrEnrollmentRejected
// wrapping that outcome.
func RedeemEnrollmentToken(ctx context.Context, svc *enrollment.Service, token string, rctx enrollment.RedeemContext) (authz.Agent, *enrollment.RedeemResult, error) {
	redeemed, err := svc.RedeemEnrollmentToken(ctx, token, rctx)
	if err != nil {
		return authz.Agent{}, nil, err
	}
	if redeemed.Outcome != "success" {
		return authz.Agent{}, redeemed, fmt.Errorf("%w: %s", ErrEnrollmentRejected, redeemed.Outcome)
	}
	return authz.Agent{AgentID: redeemed.AgentID, ProjectID: redeemed.ProjectID}, redeemed, nil
}

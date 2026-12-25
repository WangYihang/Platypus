// Package enrollment mints and redeems the tokens an agent enrolls with.
// Afterwards its identity is a certificate of the project CA (internal/pki).
package enrollment

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"errors"
	"fmt"
	"maps"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/storage"
)

const (
	// EnrollmentTokenPrefix tags tokens issued as one-shot provisioning credentials.
	// Visible in logs / git / Slack so secret scanners can match it the
	// same way they do GitHub's `ghp_`.
	EnrollmentTokenPrefix = "plt_"

	// Token shape: "<prefix><id>.<secret>". The id half is the primary
	// key in enrollment_tokens (indexed); the secret half is what we hash and
	// compare against the stored SHA-256 digest.
	idLen     = 20
	secretLen = 20

	// DefaultEnrollmentTokenTTL is applied when an issue request leaves ttl_seconds
	// unset. Short enough that an accidentally-leaked token burns out
	// quickly; long enough to survive manual copy-paste flows.
	DefaultEnrollmentTokenTTL = 1 * time.Hour
)

// enc is unpadded lowercase base32 — URL-safe, case-insensitive, and
// (critically for test stability and log grep) free of confusable chars
// like I/l/0/O once decoded to lowercase.
var enc = base32.StdEncoding.WithPadding(base32.NoPadding)

// CredentialKind classifies which credential shape a caller is
// presenting. Retained as a tag on ParsedCredential for symmetry with
// other credential parsers in the codebase, but only PATs are live.
type CredentialKind int

const (
	KindUnknown CredentialKind = iota
	KindEnrollmentToken
)

// ParsedCredential is what Parse returns: a kind-tagged (id, secret)
// pair. We don't expose a combined "token" string to the rest of the
// codebase — once parsed, the two halves flow separately so nothing
// accidentally logs the whole thing.
type ParsedCredential struct {
	Kind   CredentialKind
	ID     string // e.g. "plt_abc..."
	Secret []byte // raw bytes after base32 decode
}

// ErrMalformed is returned by Parse for any string that doesn't match
// the expected `<prefix><id>.<secret>` shape.
var ErrMalformed = errors.New("enrollment: malformed credential")

// Parse splits a presented PAT credential. It does NOT validate the
// credential against storage — that's RedeemEnrollmentToken's job.
func Parse(raw string) (*ParsedCredential, error) {
	if !strings.HasPrefix(raw, EnrollmentTokenPrefix) {
		return nil, ErrMalformed
	}
	rest := strings.TrimPrefix(raw, EnrollmentTokenPrefix)
	parts := strings.SplitN(rest, ".", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return nil, ErrMalformed
	}
	secret, err := enc.DecodeString(strings.ToUpper(parts[1]))
	if err != nil {
		return nil, ErrMalformed
	}
	return &ParsedCredential{
		Kind:   KindEnrollmentToken,
		ID:     EnrollmentTokenPrefix + parts[0],
		Secret: secret,
	}, nil
}

// generate builds a fresh (id, secret, full) triple for a given prefix.
// Callers store SHA-256(secret) and return `full` to the user.
func generate(prefix string) (id string, secretBytes, hash []byte, full string, err error) {
	idRaw := make([]byte, 13) // 13 * 8 = 104 bits → 21 base32 chars, we take 20
	secretRaw := make([]byte, 13)
	if _, err = rand.Read(idRaw); err != nil {
		return "", nil, nil, "", err
	}
	if _, err = rand.Read(secretRaw); err != nil {
		return "", nil, nil, "", err
	}
	idPart := strings.ToLower(enc.EncodeToString(idRaw))[:idLen]
	secretPart := strings.ToLower(enc.EncodeToString(secretRaw))[:secretLen]
	id = prefix + idPart

	// We want to hash the DECODED secret, not the base32 text, so the
	// stored hash matches what Parse returns.
	secretBytes, err = enc.DecodeString(strings.ToUpper(secretPart))
	if err != nil {
		return "", nil, nil, "", fmt.Errorf("decode freshly-generated secret: %w", err)
	}
	h := sha256.Sum256(secretBytes)
	hash = h[:]
	full = id + "." + secretPart
	return
}

// Service ties the storage repos together and exposes the enrollment
// operations that handlers / agents call.
type Service struct {
	db *storage.DB
	// pki is optional — when set, enrollment responses include a
	// freshly-signed agent identity cert. When nil, only the
	// session_token is returned (test-only path).
	pki PKIIssuer
	// settings is optional — when set, MintInstallArtifact consults
	// it for the default PAT TTL so admins can tune the default from
	// the Web UI without a server restart. When nil, falls back to
	// the DefaultEnrollmentTokenTTL constant.
	settings SettingsProvider
	// firstRefusal is optional, see WithFirstRefusal.
	firstRefusal func(kind, ip string) bool

	mu        sync.Mutex
	givenBack map[string]*givenBack // by token
}

// givenBack counts the uses of a token that were given back since then.
type givenBack struct {
	since time.Time
	uses  int
}

// A server that cannot enroll agents may fail each for a while. A token of
// which more is given back stays used, else whoever has it could go on
// without end: each attempt leaves rows behind.
const (
	maxGivenBack    = 20
	givenBackPeriod = time.Hour
)

// ErrGivenBackOften is GiveBackToken's when a token failed too often.
var ErrGivenBackOften = errors.New("enrollment: the token failed too often, its use counts")

// SettingsProvider exposes the subset of settings.Registry the
// enrollment package consults at mint time. Kept as an interface so
// enrollment has no compile-time dependency on internal/settings.
type SettingsProvider interface {
	PATDefaultTTL() time.Duration
}

// PKIIssuer is the subset of internal/pki.Service that enrollment
// depends on. Declared as an interface so the enrollment package
// doesn't import internal/pki directly — that keeps the dep graph
// linear (pki → enrollment → nothing pki-aware).
type PKIIssuer interface {
	// IssueForAgent issues a cert binding (agent_id, pubkey). The
	// caller passes a raw Ed25519 pubkey; the implementation handles
	// CA ensure + serial alloc + signing atomically. Returns empty
	// strings with nil error if PKI isn't configured on the server;
	// returns non-nil error for hard failures (KEK missing, etc).
	IssueForAgent(ctx context.Context, projectID, agentID string, pubkey []byte, reason string) (certPEM, caPEM string, err error)
}

func New(db *storage.DB) *Service { return &Service{db: db} }

// WithPKI attaches a PKI issuer. Call this during bootstrap after
// both services are constructed. Calling it more than once replaces
// the issuer — useful for tests.
func (s *Service) WithPKI(p PKIIssuer) *Service {
	s.pki = p
	return s
}

// WithSettings attaches a settings provider used for default-TTL
// lookups on mint. Idempotent.
func (s *Service) WithSettings(sp SettingsProvider) *Service {
	s.settings = sp
	return s
}

// WithFirstRefusal records a refused install link or token only when first says
// that the address was not refused in the same way for a while. nil records all.
func (s *Service) WithFirstRefusal(first func(kind, ip string) bool) *Service {
	s.firstRefusal = first
	return s
}

func (s *Service) isFirstRefusal(kind, ip string) bool {
	return s.firstRefusal == nil || s.firstRefusal(kind, ip)
}

// IssueEnrollmentTokenResult is what Mint returns. PlaintextToken is the only
// moment the plaintext exists in memory — the caller must return it in
// the HTTP response and then drop the reference.
type IssueEnrollmentTokenResult struct {
	TokenID        string
	PlaintextToken string
	// ExpiresAt is nil when the token never expires.
	ExpiresAt *time.Time
	Token     *storage.EnrollmentToken
}

// MintEnrollmentTokenInput captures all operator-supplied fields for a new PAT.
// Zero values get sensible defaults; MaxUses=0 is coerced to 1.
// NoExpiry / UnlimitedUses are explicit opt-ins stored as NULL in the
// database (never expires / unlimited uses); they bypass the defaults
// without changing the historical API behaviour.
type MintEnrollmentTokenInput struct {
	ProjectID        string
	IssuedByUser     string
	Description      string
	TTL              time.Duration
	MaxUses          int
	NoExpiry         bool
	UnlimitedUses    bool
	BindingMachineID string
	BindingHostAlias string
	// PlaintextToken registers an operator-supplied token instead of
	// generating a random one. It must parse with Parse (`plt_<id>.<secret>`).
	PlaintextToken string
	// AutoApprove pre-authorizes the host that redeems this token —
	// the resulting hosts row enrolls straight to `approved` instead
	// of the default `pending`. Used for automation flows (Ansible,
	// CI, cloud-init) where there's no human-in-the-loop step. The
	// admin mint dialog has to opt in explicitly.
	AutoApprove bool
}

func (s *Service) MintEnrollmentToken(ctx context.Context, in MintEnrollmentTokenInput) (*IssueEnrollmentTokenResult, error) {
	if in.ProjectID == "" || in.IssuedByUser == "" {
		return nil, errors.New("enrollment: project_id and issued_by_user required")
	}
	expiresAt := enrollmentTokenExpiry(in.NoExpiry, in.TTL)
	maxUses := enrollmentTokenMaxUses(in.UnlimitedUses, in.MaxUses)
	id, hash, full, err := enrollmentTokenMaterial(in.PlaintextToken)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	tok := &storage.EnrollmentToken{
		TokenID:          id,
		SecretHash:       hash,
		ProjectID:        in.ProjectID,
		IssuedByUser:     in.IssuedByUser,
		IssuedAt:         now,
		ExpiresAt:        expiresAt,
		MaxUses:          maxUses,
		BindingMachineID: strings.TrimSpace(in.BindingMachineID),
		BindingHostAlias: in.BindingHostAlias,
		Description:      in.Description,
		AutoApprove:      in.AutoApprove,
	}
	if err := s.db.EnrollmentTokens().Create(ctx, tok); err != nil {
		return nil, fmt.Errorf("enrollment: create PAT: %w", err)
	}
	return &IssueEnrollmentTokenResult{
		TokenID:        id,
		PlaintextToken: full,
		ExpiresAt:      tok.ExpiresAt,
		Token:          tok,
	}, nil
}

func enrollmentTokenExpiry(noExpiry bool, ttl time.Duration) *time.Time {
	if noExpiry {
		return nil
	}
	if ttl <= 0 {
		ttl = DefaultEnrollmentTokenTTL
	}
	t := time.Now().UTC().Add(ttl)
	return &t
}

func enrollmentTokenMaxUses(unlimited bool, maxUses int) *int {
	if unlimited {
		return nil
	}
	if maxUses <= 0 {
		maxUses = 1
	}
	return &maxUses
}

func enrollmentTokenMaterial(plaintext string) (string, []byte, string, error) {
	if plaintext == "" {
		id, _, hash, full, err := generate(EnrollmentTokenPrefix)
		return id, hash, full, err
	}
	raw := strings.TrimSpace(plaintext)
	parsed, err := Parse(raw)
	if err != nil || parsed.Kind != KindEnrollmentToken {
		return "", nil, "", ErrMalformed
	}
	sum := sha256.Sum256(parsed.Secret)
	return parsed.ID, sum[:], raw, nil
}

// RevokeEnrollmentToken marks a PAT revoked and records the action in
// admin_audit_log. Returns ErrNotFound if the id doesn't match any row.
func (s *Service) RevokeEnrollmentToken(ctx context.Context, tokenID, actorUser, reason string) error {
	if err := s.db.EnrollmentTokens().Revoke(ctx, tokenID, actorUser, reason, time.Now().UTC()); err != nil {
		return err
	}
	return nil
}

// RedeemResult is what a redeemed token gives. CertPEM and CAPem are set only
// if the caller supplied a public key; the enroll handler does not, and issues
// the certificate from the CSR.
type RedeemResult struct {
	// TokenID is the token that was used, "" if none was.
	TokenID string

	AgentID   string
	ProjectID string
	Outcome   string // "success" always on nil error; diagnostic string otherwise

	CertPEM string
	CAPem   string

	// AutoApprove is that of the token: the host is approved at once instead
	// of waiting for an admin.
	AutoApprove bool

	// PluginSpecs are the plugins that the operator chose for the install
	// link; the enroll handler stores them on the host. nil for a token that
	// was made without one: the host then gets the system plugins.
	PluginSpecs []storage.PluginSpec

	// Join is what the token has more if it is a join key, else nil.
	Join *storage.JoinKey
}

// Repeated tells whether the agent sent the same request before: it gets its
// certificate again, and no use was counted.
func (r *RedeemResult) Repeated() bool {
	return r.Outcome == string(storage.EnrollmentOutcomeRepeated) && r.AgentID != ""
}

// RedeemContext is the per-request metadata the enrollment code needs
// to record audit events. ClientIP is the agent's apparent address.
type RedeemContext struct {
	ClientIP string
	// MachineID is compared with the machine the token is restricted to.
	MachineID string
	Hostname  string

	// AgentPubKey is the agent's Ed25519 key. With it, and with a PKI, the
	// result has a certificate for that key; without it none.
	AgentPubKey []byte
	// KeyHash names the key of the CSR, so that a join key knows a request that
	// is sent again.
	KeyHash string
}

// GiveBackToken returns the use of the token behind res: the server could
// not enroll the agent, which has got nothing for it and tries again with
// the same token.
func (s *Service) GiveBackToken(ctx context.Context, res *RedeemResult) error {
	if !s.mayGiveBack(res.TokenID, time.Now()) {
		return ErrGivenBackOften
	}
	return s.db.EnrollmentTokens().GiveBack(ctx, res.TokenID, res.AgentID)
}

func (s *Service) mayGiveBack(tokenID string, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	maps.DeleteFunc(s.givenBack, func(_ string, g *givenBack) bool { return now.Sub(g.since) >= givenBackPeriod })
	g := s.givenBack[tokenID]
	if g == nil {
		g = &givenBack{since: now}
		if s.givenBack == nil {
			s.givenBack = map[string]*givenBack{}
		}
		s.givenBack[tokenID] = g
	}
	g.uses++
	return g.uses <= maxGivenBack
}

// RedeemEnrollmentToken verifies the token, takes one use of it, assigns a new
// agent id and writes the audit events. The agent's credential is the
// certificate that the caller issues for the returned ids. The Outcome is
// always set.
func (s *Service) RedeemEnrollmentToken(ctx context.Context, raw string, rctx RedeemContext) (*RedeemResult, error) {
	parsed, parseErr := Parse(raw)
	if parseErr != nil || parsed.Kind != KindEnrollmentToken {
		s.logRedemption(ctx, "", rctx, "", "malformed", "")
		return &RedeemResult{Outcome: "malformed"}, ErrMalformed
	}

	// The caller signs the CSR and returns the certificate for this new id.
	agentID := "agent-" + uuid.NewString()
	tok, outcome, err := s.db.EnrollmentTokens().TryConsume(ctx, storage.TokenUse{
		TokenID: parsed.ID, Secret: parsed.Secret, MachineID: rctx.MachineID, Now: time.Now().UTC(),
		IP: rctx.ClientIP, KeyHash: rctx.KeyHash, AgentID: agentID,
	})
	if err != nil {
		s.logRedemption(ctx, parsed.ID, rctx, "", "error", err.Error())
		return &RedeemResult{Outcome: "error"}, err
	}
	if outcome == storage.EnrollmentOutcomeRepeated && tok.Before != "" {
		return &RedeemResult{Outcome: string(outcome), TokenID: tok.TokenID, AgentID: tok.Before, ProjectID: tok.ProjectID, Join: tok.Join}, nil
	}
	if outcome != storage.EnrollmentOutcomeSuccess {
		s.logRedemption(ctx, parsed.ID, rctx, "", string(outcome), "")
		refused := &RedeemResult{Outcome: string(outcome)}
		if tok != nil {
			refused.Join = tok.Join
		}
		return refused, nil
	}
	s.logRedemption(ctx, parsed.ID, rctx, agentID, "success", "")

	certPEM, caPEM := s.maybeIssueCert(ctx, tok.ProjectID, agentID, rctx.AgentPubKey, "enroll")

	// Recover the operator's system-plugin allowlist via the install
	// token that minted this PAT. Best-effort: PATs minted outside the
	// install flow (admin REST direct mint) won't have a parent row,
	// in which case the host gets the default bundled system plugins
	// after reconciliation.
	var pluginSpecs []storage.PluginSpec
	if installTok, lookupErr := s.db.InstallDownloadTokens().GetByConsumedPATID(ctx, parsed.ID); lookupErr == nil {
		pluginSpecs = installTok.PluginSpecs
	}

	return &RedeemResult{
		TokenID:     tok.TokenID,
		AgentID:     agentID,
		ProjectID:   tok.ProjectID,
		Outcome:     "success",
		CertPEM:     certPEM,
		CAPem:       caPEM,
		AutoApprove: tok.AutoApprove,
		PluginSpecs: pluginSpecs,
		Join:        tok.Join,
	}, nil
}

// maybeIssueCert issues a certificate when there is a PKI and the caller gave
// a public key, and returns "" otherwise. The enrollment handler calls
// IssueAgentLeafFromCSR instead, where the agent proves that it holds the key.
func (s *Service) maybeIssueCert(ctx context.Context, projectID, agentID string, pubkey []byte, reason string) (string, string) {
	if s.pki == nil || len(pubkey) == 0 {
		return "", ""
	}
	certPEM, caPEM, err := s.pki.IssueForAgent(ctx, projectID, agentID, pubkey, reason)
	if err != nil {
		// The maybeIssueCert contract: log-and-return-empty. The
		// RedeemEnrollmentToken caller still emits the "success" enrollment event;
		// the CA failure surfaces in the PKI handler's own audit log.
		return "", ""
	}
	return certPEM, caPEM
}

// logRedemption writes the attempts to redeem a token to the activity log, so
// that guessing token ids shows, a refusal once for each address in a while.
// "success" stays, "error" is a fault of the server, any other outcome is
// "denied".
func (s *Service) logRedemption(ctx context.Context, tokenID string, rctx RedeemContext, agentID, outcome, errDetail string) {
	// The agent, or who says to be one, chooses these.
	tokenID, rctx.MachineID, rctx.Hostname = cut(tokenID), cut(rctx.MachineID), cut(rctx.Hostname)
	action := "pat.redeem"
	auditOutcome := storage.OutcomeDenied
	switch outcome {
	case "success":
		auditOutcome = storage.OutcomeSuccess
	case "error":
		action = "pat.redeem_failed"
		auditOutcome = storage.OutcomeError
	default:
		action = "pat.redeem_failed"
	}

	meta := map[string]any{
		"reason":     outcome,
		"machine_id": rctx.MachineID,
		"hostname":   rctx.Hostname,
	}
	if agentID != "" {
		meta["agent_id"] = agentID
	}

	// Resolve project id from the PAT row when known; the redemption
	// may fail before we have a token, in which case the event is
	// truly global (a scanning attempt that doesn't belong to any
	// project).
	var projectID *string
	kind := action + " " + outcome
	if tokenID != "" {
		if tok, err := s.db.EnrollmentTokens().Get(ctx, tokenID); err == nil {
			pid := tok.ProjectID
			projectID = &pid
			kind += " " + tokenID
		}
	}
	if auditOutcome == storage.OutcomeDenied && !s.isFirstRefusal(kind, rctx.ClientIP) {
		return
	}

	in := activity.Input{
		ProjectID:    projectID,
		ActorType:    storage.ActorTypeAgent,
		ActorIP:      rctx.ClientIP,
		ActorTokenID: tokenID,
		Category:     storage.CategoryAuth,
		Action:       action,
		TargetType:   "pat_token",
		TargetID:     tokenID,
		TargetLabel:  tokenID,
		Outcome:      auditOutcome,
		Error:        errDetail,
		SessionID:    "",
		Meta:         meta,
	}
	if agentID != "" {
		in.ActorUser = agentID // agent acts as itself once enrolled
	}
	activity.RecordWithContext(ctx, in)
}

// cut bounds a text of the activity log.
func cut(s string) string { return fmt.Sprintf("%.255s", s) }

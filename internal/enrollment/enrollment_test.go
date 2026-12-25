package enrollment_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/enrollment"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// --- Parse ------------------------------------------------------------------

func TestParse_Accepts_PAT(t *testing.T) {
	svc := newSvc(t)
	// Mint one to get a real-shaped string.
	admin, proj := bootstrap(t, svc.DB())
	res, err := svc.Svc.MintEnrollmentToken(context.Background(), enrollment.MintEnrollmentTokenInput{
		ProjectID: proj.ID, IssuedByUser: admin.ID, MaxUses: 1,
	})
	if err != nil {
		t.Fatalf("MintEnrollmentToken: %v", err)
	}

	parsed, err := enrollment.Parse(res.PlaintextToken)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if parsed.Kind != enrollment.KindEnrollmentToken {
		t.Fatalf("Kind = %v; want KindEnrollmentToken", parsed.Kind)
	}
	if !strings.HasPrefix(parsed.ID, enrollment.EnrollmentTokenPrefix) {
		t.Fatalf("ID %q missing plt_ prefix", parsed.ID)
	}
}

func TestParse_RejectsMalformed(t *testing.T) {
	cases := []string{
		"",
		"hello",
		"plt_onlyid",
		"plt_.onlysecret",
		"ghp_token",             // wrong prefix
		"sess_abc.def",          // session tokens no longer parsed (post-v2)
		"plt_abcdef.NOT-BASE32", // dashes are not valid base32 chars
	}
	for _, c := range cases {
		if _, err := enrollment.Parse(c); err != enrollment.ErrMalformed {
			t.Errorf("Parse(%q) err = %v; want ErrMalformed", c, err)
		}
	}
}

func TestMintEnrollmentToken_PredefinedToken(t *testing.T) {
	svc := newSvc(t)
	admin, proj := bootstrap(t, svc.DB())
	ctx := context.Background()
	const raw = "plt_aaaaaaaaaaaaaaaaaaaa.aaaaaaaaaaaaaaaaaaaa"

	res, err := svc.Svc.MintEnrollmentToken(ctx, enrollment.MintEnrollmentTokenInput{
		ProjectID:      proj.ID,
		IssuedByUser:   admin.ID,
		PlaintextToken: raw,
		NoExpiry:       true,
		UnlimitedUses:  true,
	})
	if err != nil {
		t.Fatalf("MintEnrollmentToken with predefined token: %v", err)
	}
	if res.PlaintextToken != raw {
		t.Errorf("PlaintextToken = %q; want configured token", res.PlaintextToken)
	}
	parsed, err := enrollment.Parse(raw)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if res.TokenID != parsed.ID {
		t.Errorf("TokenID = %q; want %q", res.TokenID, parsed.ID)
	}
	redeemed, err := svc.Svc.RedeemEnrollmentToken(ctx, raw, enrollment.RedeemContext{MachineID: "m1"})
	if err != nil {
		t.Fatalf("RedeemEnrollmentToken: %v", err)
	}
	if redeemed.Outcome != "success" {
		t.Errorf("Outcome = %q; want success", redeemed.Outcome)
	}
	if _, err := svc.Svc.MintEnrollmentToken(ctx, enrollment.MintEnrollmentTokenInput{
		ProjectID:      proj.ID,
		IssuedByUser:   admin.ID,
		PlaintextToken: "not-a-token",
	}); !errors.Is(err, enrollment.ErrMalformed) {
		t.Errorf("malformed predefined token error = %v; want ErrMalformed", err)
	}
}

// --- MintEnrollmentToken + RedeemEnrollmentToken happy path -----------------------------------------

func TestRedeemPAT_HappyPath(t *testing.T) {
	svc := newSvc(t)
	admin, proj := bootstrap(t, svc.DB())
	ctx := context.Background()

	issue, err := svc.Svc.MintEnrollmentToken(ctx, enrollment.MintEnrollmentTokenInput{
		ProjectID: proj.ID, IssuedByUser: admin.ID, MaxUses: 1,
	})
	if err != nil {
		t.Fatalf("MintEnrollmentToken: %v", err)
	}

	res, err := svc.Svc.RedeemEnrollmentToken(ctx, issue.PlaintextToken, enrollment.RedeemContext{
		ClientIP: "10.0.0.1", MachineID: "machine-1", Hostname: "webhost",
	})
	if err != nil {
		t.Fatalf("RedeemEnrollmentToken: %v", err)
	}
	if res.Outcome != "success" {
		t.Fatalf("Outcome = %q; want success", res.Outcome)
	}
	if res.AgentID == "" {
		t.Fatalf("missing agent_id: %+v", res)
	}
	if !strings.HasPrefix(res.AgentID, "agent-") {
		t.Fatalf("AgentID missing agent- prefix: %q", res.AgentID)
	}
	if res.ProjectID != proj.ID {
		t.Fatalf("ProjectID = %q; want %q", res.ProjectID, proj.ID)
	}

	// PAT is now consumed; a second redemption must fail.
	again, err := svc.Svc.RedeemEnrollmentToken(ctx, issue.PlaintextToken, enrollment.RedeemContext{})
	if err != nil {
		t.Fatalf("second RedeemEnrollmentToken: %v", err)
	}
	if again.Outcome != "max_uses_reached" {
		t.Fatalf("second Outcome = %q; want max_uses_reached", again.Outcome)
	}

	// Audit: two redemption rows in the unified activities log — one
	// success, one rejection with reason "max_uses_reached".
	// The recorder writes asynchronously, so give it a moment.
	waitForActivities(t, svc.DB(), storage.ActivityFilter{
		TargetType: "pat_token",
		TargetID:   issue.TokenID,
		Limit:      10,
	}, 2)

	evts, _, err := svc.DB().Activities().List(ctx, storage.AllHosts(), storage.ActivityFilter{
		TargetType: "pat_token",
		TargetID:   issue.TokenID,
		Limit:      10,
	})
	if err != nil {
		t.Fatalf("Activities().List: %v", err)
	}
	if len(evts) != 2 {
		t.Fatalf("activity events = %d; want 2", len(evts))
	}
	// Outcome is success or denied; reason lives in meta.
	outcomes := map[string]bool{}
	for _, e := range evts {
		outcomes[e.Outcome] = true
	}
	if !outcomes[storage.OutcomeSuccess] || !outcomes[storage.OutcomeDenied] {
		t.Fatalf("outcomes = %+v; want success + denied", outcomes)
	}
}

// --- RedeemEnrollmentToken classifications ----------------------------------------------

// The uses of a token are given back some times, then they count.
func TestGiveBackToken_Limit(t *testing.T) {
	svc := newSvc(t)
	admin, proj := bootstrap(t, svc.DB())
	ctx := context.Background()
	issue, err := svc.Svc.MintEnrollmentToken(ctx, enrollment.MintEnrollmentTokenInput{ProjectID: proj.ID, IssuedByUser: admin.ID, MaxUses: 1})
	if err != nil {
		t.Fatal(err)
	}
	for given := 0; ; given++ {
		res, err := svc.Svc.RedeemEnrollmentToken(ctx, issue.PlaintextToken, enrollment.RedeemContext{MachineID: "m"})
		if err != nil || res.Outcome != "success" {
			t.Fatalf("try %d: %+v, %v", given, res, err)
		}
		err = svc.Svc.GiveBackToken(ctx, res)
		if err == nil {
			continue
		}
		if !errors.Is(err, enrollment.ErrGivenBackOften) || given != 20 {
			t.Fatalf("after %d: %v", given, err)
		}
		break
	}
	res, err := svc.Svc.RedeemEnrollmentToken(ctx, issue.PlaintextToken, enrollment.RedeemContext{MachineID: "m"})
	if err != nil || res.Outcome != "max_uses_reached" {
		t.Errorf("afterwards: %+v, %v", res, err)
	}
}

func TestRedeemPAT_Malformed(t *testing.T) {
	svc := newSvc(t)
	res, err := svc.Svc.RedeemEnrollmentToken(context.Background(), "garbage", enrollment.RedeemContext{})
	if err != enrollment.ErrMalformed {
		t.Fatalf("err = %v; want ErrMalformed", err)
	}
	if res.Outcome != "malformed" {
		t.Fatalf("Outcome = %q", res.Outcome)
	}
}

// --- helpers ---------------------------------------------------------------

type svcFixture struct {
	db  *storage.DB
	Svc *enrollment.Service
}

func (f *svcFixture) DB() *storage.DB { return f.db }

func newSvc(t *testing.T) *svcFixture {
	t.Helper()
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	// Install a per-test activity recorder so enrollment audit writes
	// hit this DB. Each test owns its own singleton slot; the tests
	// don't run concurrently in this package, so the race-free
	// atomic-pointer set is fine.
	activity.SetRecorder(activity.New(db))
	t.Cleanup(func() { activity.SetRecorder(nil) })
	return &svcFixture{db: db, Svc: enrollment.New(db)}
}

// waitForActivities polls the activities table until at least want rows
// match the filter, or the deadline passes. Needed because the recorder
// writes asynchronously.
func waitForActivities(t *testing.T, db *storage.DB, f storage.ActivityFilter, want int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		got, _, err := db.Activities().List(context.Background(), storage.AllHosts(), f)
		if err != nil {
			t.Fatalf("Activities().List: %v", err)
		}
		if len(got) >= want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %d activities; got %d", want, len(got))
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func bootstrap(t *testing.T, db *storage.DB) (*user.User, *storage.Project) {
	t.Helper()
	ctx := context.Background()
	u := &user.User{
		ID:           "user-admin",
		Username:     "admin",
		PasswordHash: "hash",
		Role:         user.RoleAdmin,
	}
	if err := db.Users().Create(ctx, u); err != nil {
		t.Fatalf("Users.Create: %v", err)
	}
	p := &storage.Project{
		ID:        "proj-1",
		Name:      "Project 1",
		Slug:      "p1",
		CreatedBy: u.ID,
	}
	if err := db.Projects().Create(ctx, p); err != nil {
		t.Fatalf("Projects.Create: %v", err)
	}
	return u, p
}

// Unlimited bootstrap tokens use explicit opt-in flags: NoExpiry
// stores a far-future timestamp, UnlimitedUses a high ceiling, and
// redemption still works normally.
func TestMintEnrollmentToken_Unlimited(t *testing.T) {
	svc := newSvc(t)
	admin, proj := bootstrap(t, svc.DB())
	ctx := context.Background()
	res, err := svc.Svc.MintEnrollmentToken(ctx, enrollment.MintEnrollmentTokenInput{
		ProjectID:     proj.ID,
		IssuedByUser:  admin.ID,
		AutoApprove:   true,
		NoExpiry:      true,
		UnlimitedUses: true,
	})
	if err != nil {
		t.Fatalf("MintEnrollmentToken: %v", err)
	}
	tok, err := svc.DB().EnrollmentTokens().Get(ctx, res.TokenID)
	if err != nil {
		t.Fatalf("Get minted token: %v", err)
	}
	if tok.ExpiresAt != nil {
		t.Errorf("ExpiresAt = %v; want nil (never expires)", tok.ExpiresAt)
	}
	if tok.MaxUses != nil {
		t.Errorf("MaxUses = %v; want nil (unlimited)", tok.MaxUses)
	}
	if !tok.AutoApprove {
		t.Error("AutoApprove = false; want true")
	}
	if got := tok.Status(time.Now().UTC()); got != storage.EnrollmentStatusPending {
		t.Errorf("Status = %q; want pending", got)
	}
	redeemed, err := svc.Svc.RedeemEnrollmentToken(ctx, res.PlaintextToken, enrollment.RedeemContext{
		ClientIP: "10.0.0.1", MachineID: "machine-1", Hostname: "webhost",
	})
	if err != nil {
		t.Fatalf("RedeemEnrollmentToken: %v", err)
	}
	if redeemed.Outcome != "success" || !redeemed.AutoApprove {
		t.Errorf("redeemed = %+v; want success with AutoApprove", redeemed)
	}
}

// Zero TTL/MaxUses without the unlimited opt-ins keeps the legacy
// API defaults (1 hour, single use).
func TestMintEnrollmentToken_ZeroStillDefaults(t *testing.T) {
	svc := newSvc(t)
	admin, proj := bootstrap(t, svc.DB())
	ctx := context.Background()
	before := time.Now().UTC()
	res, err := svc.Svc.MintEnrollmentToken(ctx, enrollment.MintEnrollmentTokenInput{
		ProjectID: proj.ID, IssuedByUser: admin.ID,
	})
	if err != nil {
		t.Fatalf("MintEnrollmentToken: %v", err)
	}
	if res.Token.MaxUses == nil || *res.Token.MaxUses != 1 {
		t.Errorf("MaxUses = %v; want 1", res.Token.MaxUses)
	}
	if res.ExpiresAt == nil || res.ExpiresAt.Before(before.Add(59*time.Minute)) || res.ExpiresAt.After(time.Now().Add(61*time.Minute)) {
		t.Errorf("ExpiresAt = %v; want about 1h from now", res.ExpiresAt)
	}
}

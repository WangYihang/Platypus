package server

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/enrollment"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
	"github.com/WangYihang/Platypus/internal/utils/config"
)

const testBootstrapToken = "plt_aaaaaaaaaaaaaaaaaaaa.aaaaaaaaaaaaaaaaaaaa"

func newBootstrapTestDB(t *testing.T) (*storage.DB, string) {
	t.Helper()
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	sysID, err := storage.EnsureSystemUser(context.Background(), db)
	if err != nil {
		t.Fatalf("ensure system user: %v", err)
	}
	if _, err := storage.EnsureDefaultProject(context.Background(), db, sysID); err != nil {
		t.Fatalf("ensure default project: %v", err)
	}
	return db, sysID
}

func TestProvisionBootstrap_FullAndIdempotent(t *testing.T) {
	db, sysID := newBootstrapTestDB(t)
	ctx := context.Background()
	cfg := &config.Options{
		DataDir:                             t.TempDir(),
		BootstrapAdminUsername:              "admin",
		BootstrapAdminPassword:              "correct horse battery",
		BootstrapProject:                    "acme",
		BootstrapProjectName:                "Acme Corp",
		BootstrapEnrollmentToken:            testBootstrapToken,
		BootstrapEnrollmentTokenAutoApprove: true,
	}
	if err := provisionBootstrap(ctx, cfg, db, sysID); err != nil {
		t.Fatalf("provisionBootstrap: %v", err)
	}

	u, err := db.Users().GetByUsername(ctx, "admin")
	if err != nil {
		t.Fatalf("admin user: %v", err)
	}
	if u.Role != user.RoleAdmin || !user.VerifyPassword(u.PasswordHash, "correct horse battery") {
		t.Errorf("admin = %+v; want admin with verifiable password", u)
	}
	p, err := db.Projects().GetBySlug(ctx, "acme")
	if err != nil {
		t.Fatalf("acme project: %v", err)
	}
	if p.Name != "Acme Corp" || p.CreatedBy != u.ID {
		t.Errorf("project = %+v; want Acme Corp created by admin", p)
	}

	parsed, err := enrollment.Parse(testBootstrapToken)
	if err != nil {
		t.Fatalf("parse configured token: %v", err)
	}
	tok, err := db.EnrollmentTokens().Get(ctx, parsed.ID)
	if err != nil {
		t.Fatalf("lookup token: %v", err)
	}
	if tok.ProjectID != p.ID || tok.IssuedByUser != u.ID || !tok.AutoApprove {
		t.Errorf("token row = %+v; want project=%s issuer=%s auto_approve=true", tok, p.ID, u.ID)
	}
	if tok.MaxUses != nil {
		t.Errorf("MaxUses = %v; want nil (unlimited)", tok.MaxUses)
	}
	if tok.ExpiresAt != nil {
		t.Errorf("ExpiresAt = %v; want nil (never expires)", tok.ExpiresAt)
	}

	// Second startup with the same config changes nothing and keeps
	// the same token registration.
	if err := provisionBootstrap(ctx, cfg, db, sysID); err != nil {
		t.Fatalf("second provisionBootstrap: %v", err)
	}
	users, err := db.Users().List(ctx)
	if err != nil {
		t.Fatalf("list users: %v", err)
	}
	if len(users) != 1 {
		t.Errorf("users after restart = %d; want 1", len(users))
	}
	projects, err := db.Projects().List(ctx)
	if err != nil {
		t.Fatalf("list projects: %v", err)
	}
	if len(projects) != 2 { // default + acme
		t.Errorf("projects after restart = %d; want 2", len(projects))
	}
	toks, _, err := db.EnrollmentTokens().ListByProject(ctx, p.ID, true, storage.PageOpts{})
	if err != nil {
		t.Fatalf("list tokens: %v", err)
	}
	if len(toks) != 1 {
		t.Errorf("tokens after restart = %d; want 1", len(toks))
	}
}

func TestProvisionBootstrap_DefaultProjectAndFiniteToken(t *testing.T) {
	db, sysID := newBootstrapTestDB(t)
	ctx := context.Background()
	cfg := &config.Options{
		DataDir:                         t.TempDir(),
		BootstrapEnrollmentToken:        testBootstrapToken,
		BootstrapEnrollmentTokenTTL:     2 * time.Hour,
		BootstrapEnrollmentTokenMaxUses: 3,
	}
	if err := provisionBootstrap(ctx, cfg, db, sysID); err != nil {
		t.Fatalf("provisionBootstrap: %v", err)
	}
	parsed, err := enrollment.Parse(testBootstrapToken)
	if err != nil {
		t.Fatalf("parse token: %v", err)
	}
	tok, err := db.EnrollmentTokens().Get(ctx, parsed.ID)
	if err != nil {
		t.Fatalf("lookup token: %v", err)
	}
	if tok.ProjectID != storage.DefaultProjectID {
		t.Errorf("ProjectID = %q; want %q", tok.ProjectID, storage.DefaultProjectID)
	}
	if tok.MaxUses == nil || *tok.MaxUses != 3 {
		t.Errorf("MaxUses = %v; want 3", tok.MaxUses)
	}
	if tok.ExpiresAt == nil {
		t.Fatal("ExpiresAt = nil; want about 2h from now")
	}
	if d := time.Until(*tok.ExpiresAt); d < 90*time.Minute || d > 130*time.Minute {
		t.Errorf("ExpiresAt is %v away; want about 2h", d)
	}
	// No admin configured: issuance uses the seeded system user.
	if tok.IssuedByUser != storage.SystemUserID {
		t.Errorf("IssuedByUser = %q; want %q", tok.IssuedByUser, storage.SystemUserID)
	}
}

func TestProvisionBootstrap_TokenConflict(t *testing.T) {
	db, sysID := newBootstrapTestDB(t)
	ctx := context.Background()
	if err := provisionBootstrap(ctx, &config.Options{
		DataDir:                  t.TempDir(),
		BootstrapEnrollmentToken: testBootstrapToken,
	}, db, sysID); err != nil {
		t.Fatalf("first provisionBootstrap: %v", err)
	}
	other := "plt_" + strings.Repeat("a", 20) + "." + "b" + strings.Repeat("a", 19)
	err := provisionBootstrap(ctx, &config.Options{
		DataDir:                  t.TempDir(),
		BootstrapEnrollmentToken: other,
	}, db, sysID)
	if err == nil || !strings.Contains(err.Error(), "different secret") {
		t.Fatalf("provisionBootstrap conflicting token error = %v; want different-secret conflict", err)
	}
}

// A short password stops the first start, before there is an admin. It does
// not stop a server that has one.
func TestProvisionBootstrap_ShortPassword(t *testing.T) {
	db, sysID := newBootstrapTestDB(t)
	ctx := context.Background()
	cfg := &config.Options{DataDir: t.TempDir(), BootstrapAdminUsername: "admin", BootstrapAdminPassword: "1234567"}
	err := provisionBootstrap(ctx, cfg, db, sysID)
	if !errors.Is(err, user.ErrPasswordTooShort) || !strings.Contains(err.Error(), "PLATYPUS_BOOTSTRAP_ADMIN_PASSWORD") {
		t.Fatalf("empty server: %v; want ErrPasswordTooShort with the name of the setting", err)
	}
	if n, err := db.Users().Count(ctx); err != nil || n != 0 {
		t.Fatalf("users = %d, %v; want none", n, err)
	}
	admin := &user.User{ID: "u-1", Username: "admin", PasswordHash: "x", Role: user.RoleAdmin, CreatedAt: time.Now().UTC()}
	if err := db.Users().Create(ctx, admin); err != nil {
		t.Fatal(err)
	}
	if err := provisionBootstrap(ctx, cfg, db, sysID); err != nil {
		t.Errorf("server with an admin: %v; want it to start", err)
	}
}

func TestProvisionBootstrap_ExistingAdminNotModified(t *testing.T) {
	db, sysID := newBootstrapTestDB(t)
	ctx := context.Background()
	hashed, _ := user.HashPassword("original-pw")
	existing := &user.User{
		ID:           "u-existing",
		Username:     "alice",
		PasswordHash: hashed,
		Role:         user.RoleAdmin,
		CreatedAt:    time.Now().UTC(),
	}
	if err := db.Users().Create(ctx, existing); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	cfg := &config.Options{
		DataDir:                  t.TempDir(),
		BootstrapAdminUsername:   "admin",
		BootstrapAdminPassword:   "new-pw",
		BootstrapEnrollmentToken: testBootstrapToken,
	}
	if err := provisionBootstrap(ctx, cfg, db, sysID); err != nil {
		t.Fatalf("provisionBootstrap: %v", err)
	}
	if _, err := db.Users().GetByUsername(ctx, "admin"); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("bootstrap admin should be skipped when a human user exists; err=%v", err)
	}
	u, err := db.Users().GetByUsername(ctx, "alice")
	if err != nil || !user.VerifyPassword(u.PasswordHash, "original-pw") {
		t.Errorf("existing admin was modified: %+v err=%v", u, err)
	}
}

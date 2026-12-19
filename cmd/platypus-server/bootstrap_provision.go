package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/WangYihang/Platypus/internal/enrollment"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
	"github.com/WangYihang/Platypus/internal/utils/config"
)

// provisionBootstrap implements the optional unattended first-start
// provisioning configured via --bootstrap-* (PLATYPUS_BOOTSTRAP_*).
// Every step is idempotent:
//
//   - the first admin is created only when no human user exists yet;
//   - the configured project is reused if its slug already exists;
//   - the enrollment token file is reused while the token it names is
//     still valid for the project.
//
// The plaintext enrollment token is written to
// <data-dir>/bootstrap-enrollment.token (0600) and never logged.
func provisionBootstrap(ctx context.Context, cfg *config.Options, db *storage.DB, systemUserID string) error {
	if cfg.BootstrapAdminUsername == "" && cfg.BootstrapProject == "" && !cfg.BootstrapEnrollmentToken {
		return nil
	}

	adminID, err := ensureBootstrapAdmin(ctx, cfg, db)
	if err != nil {
		return err
	}

	projectID, err := ensureBootstrapProject(ctx, cfg, db, adminID, systemUserID)
	if err != nil {
		return err
	}

	if !cfg.BootstrapEnrollmentToken {
		return nil
	}
	return ensureBootstrapEnrollmentToken(ctx, cfg, db, projectID, adminID, systemUserID)
}

func ensureBootstrapAdmin(ctx context.Context, cfg *config.Options, db *storage.DB) (string, error) {
	username := strings.TrimSpace(cfg.BootstrapAdminUsername)
	if username == "" {
		return "", nil
	}
	existing, err := db.Users().GetByUsername(ctx, username)
	if err == nil {
		log.L.Info("bootstrap_admin_exists", "username", username, "user_id", existing.ID)
		return existing.ID, nil
	}
	if !errors.Is(err, storage.ErrNotFound) {
		return "", fmt.Errorf("lookup bootstrap admin %q: %w", username, err)
	}
	n, err := db.Users().Count(ctx)
	if err != nil {
		return "", fmt.Errorf("count users: %w", err)
	}
	if n > 0 {
		log.L.Warn("bootstrap_admin_skipped",
			"reason", "human users already exist",
			"username", username,
		)
		return "", nil
	}
	hashed, err := user.HashPassword(cfg.BootstrapAdminPassword)
	if err != nil {
		return "", fmt.Errorf("hash bootstrap admin password: %w", err)
	}
	u := &user.User{
		ID:           uuid.NewString(),
		Username:     username,
		PasswordHash: hashed,
		Role:         user.RoleAdmin,
		CreatedAt:    time.Now().UTC(),
	}
	if err := db.Users().Create(ctx, u); err != nil {
		// A concurrent replica may have won the race; reuse its row.
		if again, getErr := db.Users().GetByUsername(ctx, username); getErr == nil {
			return again.ID, nil
		}
		return "", fmt.Errorf("create bootstrap admin %q: %w", username, err)
	}
	log.L.Info("bootstrap_admin_created", "username", username, "user_id", u.ID)
	return u.ID, nil
}

func ensureBootstrapProject(ctx context.Context, cfg *config.Options, db *storage.DB, adminID, systemUserID string) (string, error) {
	slug := strings.TrimSpace(cfg.BootstrapProject)
	if slug == "" {
		return storage.DefaultProjectID, nil
	}
	existing, err := db.Projects().GetBySlug(ctx, slug)
	if err == nil {
		return existing.ID, nil
	}
	if !errors.Is(err, storage.ErrNotFound) {
		return "", fmt.Errorf("lookup bootstrap project %q: %w", slug, err)
	}
	name := strings.TrimSpace(cfg.BootstrapProjectName)
	if name == "" {
		name = slug
	}
	createdBy := adminID
	if createdBy == "" {
		createdBy = systemUserID
	}
	p := &storage.Project{
		ID:        uuid.NewString(),
		Name:      name,
		Slug:      slug,
		CreatedAt: time.Now().UTC(),
		CreatedBy: createdBy,
	}
	if err := db.Projects().Create(ctx, p); err != nil {
		// A concurrent replica may have won the race; reuse its row.
		if again, getErr := db.Projects().GetBySlug(ctx, slug); getErr == nil {
			return again.ID, nil
		}
		return "", fmt.Errorf("create bootstrap project %q: %w", slug, err)
	}
	log.L.Info("bootstrap_project_created", "project_id", p.ID, "slug", p.Slug, "name", p.Name)
	return p.ID, nil
}

func ensureBootstrapEnrollmentToken(ctx context.Context, cfg *config.Options, db *storage.DB, projectID, adminID, systemUserID string) error {
	issuerID := adminID
	if issuerID == "" {
		issuerID = systemUserID
	}
	path := cfg.BootstrapEnrollmentTokenPath()
	handled, err := reuseBootstrapEnrollmentToken(ctx, db, path, projectID, issuerID)
	if err != nil || handled {
		return err
	}
	return mintBootstrapEnrollmentToken(ctx, cfg, db, path, projectID, issuerID)
}

// reuseBootstrapEnrollmentToken keeps the existing token file when it
// names a still-valid token for projectID. A still-pending token from
// a different project is revoked before being replaced.
func reuseBootstrapEnrollmentToken(ctx context.Context, db *storage.DB, path, projectID, issuerID string) (bool, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, fmt.Errorf("read bootstrap enrollment token: %w", err)
	}
	parsed, err := enrollment.Parse(strings.TrimSpace(string(raw)))
	if err != nil {
		return false, nil
	}
	tok, err := db.EnrollmentTokens().Get(ctx, parsed.ID)
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			return false, nil
		}
		return false, fmt.Errorf("lookup bootstrap enrollment token: %w", err)
	}
	now := time.Now().UTC()
	if tok.Status(now) != storage.EnrollmentStatusPending {
		return false, nil
	}
	if tok.ProjectID != projectID {
		_ = db.EnrollmentTokens().Revoke(ctx, tok.TokenID, issuerID,
			"superseded by startup bootstrap", now)
		return false, nil
	}
	if err := os.Chmod(path, 0o600); err != nil {
		log.L.Warn("bootstrap_enrollment_token_chmod_failed", "path", path, "error", err.Error())
	}
	log.L.Info("bootstrap_enrollment_token_reused",
		"path", path,
		"project_id", projectID,
		"token_id", tok.TokenID,
	)
	return true, nil
}

func mintBootstrapEnrollmentToken(ctx context.Context, cfg *config.Options, db *storage.DB, path, projectID, issuerID string) error {
	input := enrollment.MintEnrollmentTokenInput{
		ProjectID:     projectID,
		IssuedByUser:  issuerID,
		Description:   "startup bootstrap enrollment token",
		TTL:           cfg.BootstrapEnrollmentTokenTTL,
		MaxUses:       cfg.BootstrapEnrollmentTokenMaxUses,
		NoExpiry:      cfg.BootstrapEnrollmentTokenTTL == 0,
		UnlimitedUses: cfg.BootstrapEnrollmentTokenMaxUses == 0,
		AutoApprove:   cfg.BootstrapEnrollmentTokenAutoApprove,
	}
	res, err := enrollment.New(db).MintEnrollmentToken(ctx, input)
	if err != nil {
		return fmt.Errorf("mint bootstrap enrollment token: %w", err)
	}
	if err := writeBootstrapTokenFile(path, []byte(res.PlaintextToken+"\n")); err != nil {
		_ = db.EnrollmentTokens().Revoke(ctx, res.TokenID, issuerID,
			"failed to persist startup bootstrap token", time.Now().UTC())
		return fmt.Errorf("write bootstrap enrollment token: %w", err)
	}
	expiresAt := "never"
	if res.ExpiresAt != nil {
		expiresAt = res.ExpiresAt.Format(time.RFC3339)
	}
	maxUses := "unlimited"
	if res.Token.MaxUses != nil {
		maxUses = fmt.Sprintf("%d", *res.Token.MaxUses)
	}
	log.L.Info("bootstrap_enrollment_token_written",
		"path", path,
		"project_id", projectID,
		"token_id", res.TokenID,
		"expires_at", expiresAt,
		"max_uses", maxUses,
		"auto_approve", cfg.BootstrapEnrollmentTokenAutoApprove,
	)
	return nil
}

func writeBootstrapTokenFile(path string, data []byte) error {
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

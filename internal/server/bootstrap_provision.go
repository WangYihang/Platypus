package server

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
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
//   - the configured enrollment token is registered if it does not
//     exist yet, and reused when its DB row matches.
//
// The plaintext enrollment token comes from the operator's configuration
// and is never logged.
func provisionBootstrap(ctx context.Context, cfg *config.Options, db *storage.DB, systemUserID string) error {
	if cfg.BootstrapAdminUsername == "" && cfg.BootstrapProject == "" && strings.TrimSpace(cfg.BootstrapEnrollmentToken) == "" {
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

	if strings.TrimSpace(cfg.BootstrapEnrollmentToken) == "" {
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
	raw := strings.TrimSpace(cfg.BootstrapEnrollmentToken)
	parsed, err := enrollment.Parse(raw)
	if err != nil {
		return fmt.Errorf("parse bootstrap enrollment token: %w", err)
	}
	issuerID := adminID
	if issuerID == "" {
		issuerID = systemUserID
	}
	handled, err := reuseBootstrapEnrollmentToken(ctx, db, parsed, projectID)
	if err != nil || handled {
		return err
	}
	return registerBootstrapEnrollmentToken(ctx, cfg, db, raw, projectID, issuerID)
}

// reuseBootstrapEnrollmentToken reports whether the configured token
// already has a matching row for projectID. A same-id row with a
// different secret or project is a configuration conflict.
func reuseBootstrapEnrollmentToken(ctx context.Context, db *storage.DB, parsed *enrollment.ParsedCredential, projectID string) (bool, error) {
	tok, err := db.EnrollmentTokens().Get(ctx, parsed.ID)
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			return false, nil
		}
		return false, fmt.Errorf("lookup bootstrap enrollment token: %w", err)
	}
	secretHash := sha256.Sum256(parsed.Secret)
	if subtle.ConstantTimeCompare(tok.SecretHash, secretHash[:]) != 1 {
		return false, fmt.Errorf("bootstrap enrollment token %s already exists with a different secret", parsed.ID)
	}
	if tok.ProjectID != projectID {
		return false, fmt.Errorf("bootstrap enrollment token %s belongs to project %q, want %q", parsed.ID, tok.ProjectID, projectID)
	}
	status := tok.Status(time.Now().UTC())
	if status == storage.EnrollmentStatusPending {
		log.L.Info("bootstrap_enrollment_token_reused",
			"project_id", projectID,
			"token_id", tok.TokenID,
		)
	} else {
		log.L.Warn("bootstrap_enrollment_token_not_pending",
			"project_id", projectID,
			"token_id", tok.TokenID,
			"status", string(status),
		)
	}
	return true, nil
}

func registerBootstrapEnrollmentToken(ctx context.Context, cfg *config.Options, db *storage.DB, raw, projectID, issuerID string) error {
	input := enrollment.MintEnrollmentTokenInput{
		ProjectID:      projectID,
		IssuedByUser:   issuerID,
		Description:    "startup bootstrap enrollment token",
		TTL:            cfg.BootstrapEnrollmentTokenTTL,
		MaxUses:        cfg.BootstrapEnrollmentTokenMaxUses,
		NoExpiry:       cfg.BootstrapEnrollmentTokenTTL == 0,
		UnlimitedUses:  cfg.BootstrapEnrollmentTokenMaxUses == 0,
		PlaintextToken: raw,
		AutoApprove:    cfg.BootstrapEnrollmentTokenAutoApprove,
	}
	res, err := enrollment.New(db).MintEnrollmentToken(ctx, input)
	if err != nil {
		return fmt.Errorf("register bootstrap enrollment token: %w", err)
	}
	expiresAt := "never"
	if res.ExpiresAt != nil {
		expiresAt = res.ExpiresAt.Format(time.RFC3339)
	}
	maxUses := "unlimited"
	if res.Token.MaxUses != nil {
		maxUses = fmt.Sprintf("%d", *res.Token.MaxUses)
	}
	log.L.Info("bootstrap_enrollment_token_registered",
		"project_id", projectID,
		"token_id", res.TokenID,
		"expires_at", expiresAt,
		"max_uses", maxUses,
		"auto_approve", cfg.BootstrapEnrollmentTokenAutoApprove,
	)
	return nil
}

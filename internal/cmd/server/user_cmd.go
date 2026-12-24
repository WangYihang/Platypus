package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/utils/config"
)

// userCmd is `platypus-server user ...`, for when no administrator can sign in.
type userCmd struct {
	RemoveSecondFactor struct {
		Name string `arg:"" help:"The user name."`
	} `cmd:"" help:"Remove the second factor of a user who lost the phone and the recovery codes, and end their sessions."`
}

func runRemoveSecondFactor(cfg *config.Options, name string, out io.Writer) int {
	db, err := storage.OpenURL(cfg.DatabaseDSN())
	if err != nil {
		fmt.Fprintln(os.Stderr, "platypus-server: open database:", err)
		return 1
	}
	defer db.Close()
	if err := removeSecondFactor(context.Background(), db, name, out); err != nil {
		fmt.Fprintln(os.Stderr, "platypus-server:", err)
		return 1
	}
	return 0
}

func removeSecondFactor(ctx context.Context, db *storage.DB, name string, out io.Writer) error {
	u, err := db.Users().GetByUsername(ctx, name)
	if errors.Is(err, storage.ErrNotFound) {
		return fmt.Errorf("there is no user %q", name)
	}
	if err != nil {
		return err
	}
	_, err = db.SecondFactors().Get(ctx, u.ID)
	if errors.Is(err, storage.ErrNotFound) {
		return fmt.Errorf("%s has no second factor", u.Username)
	}
	if err != nil {
		return err
	}
	// The sessions first: if this fails, running it again does both.
	n, err := db.AuthTokens().RevokeAllSessionsForUser(ctx, u.ID, "", "second factor removed", time.Now().UTC())
	if err != nil {
		return fmt.Errorf("end the sessions: %w", err)
	}
	if err := db.SecondFactors().Change(ctx, u.ID, (*storage.SecondFactorTx).Remove); err != nil {
		return fmt.Errorf("remove the second factor: %w", err)
	}
	fmt.Fprintf(out, "Removed the second factor of %s and ended %d session(s). %s now signs in with the password alone.\n", u.Username, n, u.Username)
	err = db.Activities().Record(ctx, &storage.Activity{
		At: time.Now().UTC(), ActorType: storage.ActorTypeSystem, ActorUser: "system:command-line",
		Category: storage.CategoryUser, Action: "user.second_factor_remove", Outcome: storage.OutcomeSuccess,
		TargetType: "user", TargetID: u.ID, TargetLabel: u.Username,
		Meta: fmt.Sprintf(`{"sessions_revoked":%d}`, n),
	})
	if err != nil {
		return fmt.Errorf("it is removed, but the activity log has no entry: %w", err)
	}
	return nil
}

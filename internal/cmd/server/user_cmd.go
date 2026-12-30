package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/secondfactor"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
	"github.com/WangYihang/Platypus/internal/utils/config"
	"github.com/WangYihang/Platypus/internal/utils/secretfile"
)

// userCmd is `platypus-server user ...`, for when no administrator can sign in,
// and for scripts: no access token can make an administrator.
type userCmd struct {
	MakeAdmin struct {
		Name string `arg:"" help:"The user name. Without such a user, one is created with the password."`
		newPasswordFlag
	} `cmd:"" help:"Make a user a global administrator, or create one."`
	SetPassword struct {
		Name string `arg:"" help:"The user name."`
		newPasswordFlag
		RemovePasskeys bool `name:"remove-passkeys" help:"Also remove all passkeys of the user, if somebody else may have used the account."`
	} `cmd:"" help:"Set the password of a user, also of an administrator, and end their sessions and tokens."`
	RemoveSecondFactor struct {
		Name string `arg:"" help:"The user name."`
	} `cmd:"" help:"Remove the second factor of a user who lost the phone and the recovery codes, and end their sessions."`
	RemovePasskeys struct {
		Name string `arg:"" help:"The user name."`
	} `cmd:"" help:"Remove all passkeys of a user who lost a device, and end their sessions."`
}

// newPasswordFlag is where a new password comes from.
type newPasswordFlag struct {
	PasswordFile string `name:"password-file" placeholder:"PATH" help:"Read the new password from this file; without it the command asks for it."`
}

func (f newPasswordFlag) hash(ctx context.Context, db *storage.DB, name string) (string, error) {
	shortest, err := settings.MinPasswordLength(ctx, db)
	if err != nil {
		return "", fmt.Errorf("read the shortest password: %w", err)
	}
	pw, err := secretfile.Resolve("--password", "", f.PasswordFile)
	if err == nil && pw == "" {
		check := func(pw string) error { return user.CheckNewPassword(pw, name, shortest) }
		pw, err = askPassword(ctx, os.Stderr, "New password of "+name+": ", "set --password-file", check)
	}
	if err != nil {
		return "", err
	}
	return user.HashNewPassword(pw, name, shortest)
}

// runUser runs one of the commands of userCmd.
func runUser(cfg *config.Options, cmd userCmd, command string, out io.Writer) int {
	ctx, stop := interruptible()
	defer stop()
	db, err := storage.OpenURL(cfg.DatabaseDSN())
	if err != nil {
		fmt.Fprintln(os.Stderr, "platypus-server: open database:", err)
		return 1
	}
	defer db.Close()
	switch name, _, _ := strings.Cut(command, " "); name {
	case "make-admin":
		err = makeAdmin(ctx, db, cmd.MakeAdmin.Name, cmd.MakeAdmin.newPasswordFlag, out)
	case "set-password":
		err = setPassword(ctx, db, cmd.SetPassword.Name, cmd.SetPassword.newPasswordFlag, cmd.SetPassword.RemovePasskeys, out)
	case "remove-passkeys":
		err = removePasskeys(ctx, db, cmd.RemovePasskeys.Name, out)
	default:
		err = removeSecondFactor(ctx, db, cmd.RemoveSecondFactor.Name, out)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "platypus-server:", err)
		return 1
	}
	return 0
}

func findUser(ctx context.Context, db *storage.DB, name string) (*user.User, error) {
	u, err := db.Users().GetByUsername(ctx, name)
	if errors.Is(err, storage.ErrNotFound) || err == nil && u.ID == storage.SystemUserID {
		return nil, fmt.Errorf("there is no user %q: %w", name, storage.ErrNotFound)
	}
	return u, err
}

func makeAdmin(ctx context.Context, db *storage.DB, name string, password newPasswordFlag, out io.Writer) error {
	u, err := findUser(ctx, db, name)
	if errors.Is(err, storage.ErrNotFound) {
		return createAdmin(ctx, db, name, password, out)
	}
	if err != nil {
		return err
	}
	if password.PasswordFile != "" {
		return fmt.Errorf("%s has a password already: leave --password-file out, or use set-password", u.Username)
	}
	if u.Role == user.RoleAdmin {
		return fmt.Errorf("%s is a global administrator already", u.Username)
	}
	if err := db.Users().UpdateRole(ctx, u.ID, user.RoleAdmin, nil); err != nil {
		return fmt.Errorf("change the role: %w", err)
	}
	fmt.Fprintf(out, "%s is a global administrator now. A running server knows it within 30 seconds.\n", u.Username)
	return record(ctx, db, u, "user.update", map[string]any{"role": user.RoleAdmin}, newAdmin(u))
}

func createAdmin(ctx context.Context, db *storage.DB, name string, password newPasswordFlag, out io.Writer) error {
	name, err := operations.NewUserName(name)
	if err != nil {
		return err
	}
	hash, err := password.hash(ctx, db, name)
	if err != nil {
		return err
	}
	u := &user.User{ID: uuid.NewString(), Username: name, PasswordHash: hash, Role: user.RoleAdmin, CreatedAt: time.Now().UTC()}
	if err := db.Users().Create(ctx, u); err != nil {
		return fmt.Errorf("create %s: %w", name, err)
	}
	fmt.Fprintf(out, "Created the global administrator %s.\n", name)
	return record(ctx, db, u, "user.create", map[string]any{"role": user.RoleAdmin}, newAdmin(u))
}

func setPassword(ctx context.Context, db *storage.DB, name string, password newPasswordFlag, passkeys bool, out io.Writer) error {
	u, err := findUser(ctx, db, name)
	if err != nil {
		return err
	}
	hash, err := password.hash(ctx, db, u.Username)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	done, err := db.Users().ResetPassword(ctx, storage.PasswordReset{
		UserID: u.ID, Hash: hash, RemovePasskeys: passkeys, Reason: "password set on the server", At: now,
	}, nil)
	if err != nil {
		return fmt.Errorf("set the password: %w", err)
	}
	sessions, err := db.AuthTokens().RevokeAllSessionsForUser(ctx, u.ID, "", "password set on the server", now)
	if err != nil {
		return fmt.Errorf("the password is set, but the sessions go on: %w", err)
	}
	tokens, err := db.AuthTokens().RevokeAllPATsForUser(ctx, u.ID, "", "password set on the server", now)
	if err != nil {
		return fmt.Errorf("the password is set, but the access tokens go on: %w", err)
	}
	sessions += done.Sessions
	about := map[string]any{"password_changed": true, "sessions_revoked": sessions, "tokens_revoked": len(tokens)}
	gone := ""
	if passkeys {
		about["passkeys_removed"] = done.Passkeys
		gone = fmt.Sprintf("Removed %d passkey(s). ", done.Passkeys)
	}
	fmt.Fprintf(out, "%s has the new password. %sEnded %d session(s) and %d access token(s). A running server knows it within 30 seconds.\n", u.Username, gone, sessions, len(tokens))
	var lost []string
	if role, err := db.Roles().Get(ctx, string(u.Role)); err != nil || secondfactor.Administrator(u.Role, role.Permissions) {
		lost = append(lost, storage.RemovedPassword)
	}
	if done.Passkeys > 0 {
		lost = append(lost, storage.RemovedPasskeys)
	}
	if len(lost) == 0 {
		return record(ctx, db, u, "user.update", about)
	}
	return record(ctx, db, u, "user.update", about, removed(ctx, db, u, lost...))
}

func removeSecondFactor(ctx context.Context, db *storage.DB, name string, out io.Writer) error {
	u, err := findUser(ctx, db, name)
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
	fmt.Fprintf(out, "Removed the second factor of %s and ended %d session(s). %s now signs in with the password alone. A running server knows it within 30 seconds.\n", u.Username, n, u.Username)
	return record(ctx, db, u, "user.second_factor_remove", map[string]any{"sessions_revoked": n}, removed(ctx, db, u, storage.RemovedSecondFactor))
}

func removePasskeys(ctx context.Context, db *storage.DB, name string, out io.Writer) error {
	u, err := findUser(ctx, db, name)
	if err != nil {
		return err
	}
	has, err := db.Passkeys().OfUser(ctx, u.ID)
	if err != nil {
		return err
	}
	if len(has) == 0 {
		return fmt.Errorf("%s has no passkey", u.Username)
	}
	// The passkeys first: one could sign in again between the two.
	all, err := db.Passkeys().RemoveAll(ctx, u.ID, nil)
	if err != nil {
		return fmt.Errorf("remove the passkeys: %w", err)
	}
	n, err := db.AuthTokens().RevokeAllSessionsForUser(ctx, u.ID, "", "passkeys removed", time.Now().UTC())
	if err != nil {
		return fmt.Errorf("the passkeys are removed, but not all sessions ended (platypus-server user set-password ends them): %w", err)
	}
	fmt.Fprintf(out, "Removed %d passkey(s) of %s and ended %d session(s). %s now signs in with the password. A running server knows it within 30 seconds.\n", all, u.Username, n, u.Username)
	return record(ctx, db, u, "user.passkeys_remove", map[string]any{"passkeys": all, "sessions_revoked": n}, removed(ctx, db, u, storage.RemovedPasskeys))
}

// newAdmin tells the channels of the server that u is an administrator now.
func newAdmin(u *user.User) storage.AccountEvent {
	return storage.AccountEvent{Event: storage.EventNewAdmin, Account: storage.EventAccount{User: u.Username}}
}

// removed tells them what was taken away from u.
func removed(ctx context.Context, db *storage.DB, u *user.User, what ...string) storage.AccountEvent {
	e, err := operations.ProtectionRemoved(ctx, db, u, what...)
	if err != nil { // it is told without what is left
		fmt.Fprintln(os.Stderr, "platypus-server: read what protects the account:", err)
	}
	return e
}

// record writes what was done to u into the activity log, and tells the channels
// of the server.
func record(ctx context.Context, db *storage.DB, u *user.User, action string, about map[string]any, tells ...storage.AccountEvent) error {
	meta, err := json.Marshal(about)
	if err == nil {
		err = db.Activities().Record(ctx, &storage.Activity{
			At: time.Now().UTC(), ActorType: storage.ActorTypeSystem, ActorUser: "system:command-line",
			Category: storage.CategoryUser, Action: action, Outcome: storage.OutcomeSuccess,
			TargetType: "user", TargetID: u.ID, TargetLabel: u.Username, Meta: string(meta), Tells: tells,
		})
	}
	if err != nil {
		return fmt.Errorf("it is done, but the activity log has no entry: %w", err)
	}
	return nil
}

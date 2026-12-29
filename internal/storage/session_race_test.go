package storage_test

import (
	"testing"
	"time"
)

// A session that gives a sign-in for terminals while all sessions of the user
// end: that sign-in ends too.
func TestRevokeAllSessions_WhileOneGivesASignIn(t *testing.T) {
	db, ctx := newAuthDB(t), t.Context()
	makeUser(t, db, "lee")
	if err := db.AuthTokens().CreateSession(ctx, sessionRow("ses_1", "lee")); err != nil {
		t.Fatal(err)
	}
	// As CreateSessionWith does, up to its commit.
	giving, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = giving.Rollback() }()
	for _, q := range []string{
		`UPDATE auth_tokens SET revoked_at = NULL WHERE token_id = 'ses_1'`,
		`INSERT INTO auth_tokens (token_id, kind, secret_hash, user_id, description, created_at, expires_at, idle_expires_at)
			SELECT 'ptm_1', kind, secret_hash, user_id, token_id, created_at, expires_at, idle_expires_at FROM auth_tokens`,
	} {
		if _, err := giving.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	ended := make(chan int, 1)
	go func() {
		n, err := db.AuthTokens().RevokeAllSessionsForUser(ctx, "lee", "", "test", time.Now())
		if err != nil {
			t.Error(err)
		}
		ended <- n
	}()
	for waits := db.Dialect.Name() != "postgres"; !waits; { // on SQLite it cannot begin
		if err := giving.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM pg_locks WHERE NOT granted AND pg_backend_pid() = ANY (pg_blocking_pids(pid)))`).Scan(&waits); err != nil {
			t.Fatal(err)
		}
	}
	if err := giving.Commit(); err != nil {
		t.Fatal(err)
	}
	if n := <-ended; n != 2 {
		t.Errorf("%d ended", n)
	}
	if left, err := db.AuthTokens().ListSessionsForUser(ctx, "lee"); err != nil || len(left) != 0 {
		t.Errorf("left: %v %v", left, err)
	}
}

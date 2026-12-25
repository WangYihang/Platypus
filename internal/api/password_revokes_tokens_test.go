package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

func seedPAT(t *testing.T, db *storage.DB, id, userID string) {
	t.Helper()
	now := time.Now().UTC()
	if err := db.AuthTokens().CreatePAT(context.Background(), &storage.PAT{
		TokenID: id, SecretHash: []byte("dummy-hash-32-bytes-padded-here-"),
		UserID: userID, Name: id, Scopes: []string{"hosts:read"}, Projects: storage.TokenProjects{All: true},
		CreatedAt: now, ExpiresAt: now.Add(24 * time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
}

func livePATs(t *testing.T, db *storage.DB, userID string) int {
	t.Helper()
	p, err := db.AuthTokens().ListPATsForUser(context.Background(), userID, false)
	if err != nil {
		t.Fatal(err)
	}
	return len(p)
}

// recordAudit routes audit rows to db; the returned func flushes them.
func recordAudit(t *testing.T, db *storage.DB) func() {
	t.Helper()
	rec := activity.New(db)
	activity.SetRecorder(rec)
	t.Cleanup(func() { activity.SetRecorder(nil) })
	return rec.Close
}

// auditMeta returns the meta of the newest audit row with the action.
func auditMeta(t *testing.T, db *storage.DB, action string) map[string]any {
	t.Helper()
	rows, _, err := db.Activities().List(context.Background(), storage.AllHosts(), storage.ActivityFilter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if r.Action != action {
			continue
		}
		m := map[string]any{}
		if r.Meta != "" {
			if err := json.Unmarshal([]byte(r.Meta), &m); err != nil {
				t.Fatalf("meta %q: %v", r.Meta, err)
			}
		}
		return m
	}
	var seen []string
	for _, r := range rows {
		seen = append(seen, r.Action)
	}
	t.Fatalf("no audit row %q in %v", action, seen)
	return nil
}

// TestAdminPasswordReset_RevokesPATs: an admin reset ends the user's
// personal access tokens as well as their sessions, and says how many
// in the audit row.
func TestAdminPasswordReset_RevokesPATs(t *testing.T) {
	r, db := usersTestSetup(t)
	flush := recordAudit(t, db)
	admin := tokenFor(t, db, user.RoleAdmin)
	bob := seedUserForAPITest(t, db, "bob", user.RoleOperator)
	mintSessionForTest(t, db, bob)
	seedPAT(t, db, "pat_bob1", bob.ID)
	seedPAT(t, db, "pat_bob2", bob.ID)

	w := probeReqWithPath(r, "PATCH", "/api/v1/users/"+bob.ID, admin, map[string]string{"password": "a-new-password"})
	if w.Code != http.StatusOK && w.Code != http.StatusNoContent {
		t.Fatalf("reset: status=%d body=%s", w.Code, w.Body.String())
	}
	if n := livePATs(t, db, bob.ID); n != 0 {
		t.Fatalf("bob has %d live PATs after an admin reset, want 0", n)
	}
	flush()
	meta := auditMeta(t, db, "user.update")
	if meta["tokens_revoked"] != float64(2) || meta["sessions_revoked"] != float64(1) {
		t.Fatalf("audit meta = %v, want tokens_revoked=2 sessions_revoked=1", meta)
	}
}

func changePassword(r http.Handler, token string, body map[string]any) *httptest.ResponseRecorder {
	b, _ := json.Marshal(body)
	req := httptest.NewRequest("PATCH", "/api/v1/auth/password", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

// TestChangePassword_KeepsPATsByDefault: a routine change leaves the
// caller's tokens alone; the audit row says none were revoked.
func TestChangePassword_KeepsPATsByDefault(t *testing.T) {
	r, db, _, u, old := passwordTestSetup(t)
	flush := recordAudit(t, db)
	tok := mintSessionFor(t, db, u)
	seedPAT(t, db, "pat_alice1", u.ID)

	w := changePassword(r, tok, map[string]any{"old_password": old, "new_password": "new-secure-pw"})
	if w.Code != http.StatusNoContent {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	if n := livePATs(t, db, u.ID); n != 1 {
		t.Fatalf("live PATs = %d, want 1", n)
	}
	flush()
	if meta := auditMeta(t, db, actionOf(t, db)); meta["tokens_revoked"] != float64(0) {
		t.Fatalf("audit meta = %v, want tokens_revoked=0", meta)
	}
}

// TestChangePassword_RevokeTokens: revoke_tokens ends every PAT of the
// caller and the audit row counts them.
func TestChangePassword_RevokeTokens(t *testing.T) {
	r, db, _, u, old := passwordTestSetup(t)
	flush := recordAudit(t, db)
	tok := mintSessionFor(t, db, u)
	mintSessionFor(t, db, u)
	seedPAT(t, db, "pat_alice1", u.ID)
	seedPAT(t, db, "pat_alice2", u.ID)
	seedPAT(t, db, "pat_alice3", u.ID)

	w := changePassword(r, tok, map[string]any{"old_password": old, "new_password": "new-secure-pw", "revoke_tokens": true})
	if w.Code != http.StatusNoContent {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	if n := livePATs(t, db, u.ID); n != 0 {
		t.Fatalf("live PATs = %d, want 0", n)
	}
	flush()
	meta := auditMeta(t, db, actionOf(t, db))
	if meta["tokens_revoked"] != float64(3) || meta["sessions_revoked"] != float64(1) {
		t.Fatalf("audit meta = %v, want tokens_revoked=3 sessions_revoked=1", meta)
	}
}

// actionOf finds the password-change audit action, whatever its name
// in the operation catalogue.
func actionOf(t *testing.T, db *storage.DB) string {
	t.Helper()
	rows, _, _ := db.Activities().List(context.Background(), storage.AllHosts(), storage.ActivityFilter{})
	for _, r := range rows {
		if strings.Contains(r.Action, "password") {
			return r.Action
		}
	}
	t.Fatal("no password audit row")
	return ""
}

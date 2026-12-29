package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/confirmation"

	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
	"github.com/WangYihang/Platypus/internal/user"
)

// probeReqWithPath fires a JSON request against handler r with an optional
// Bearer token. It exists because every v1 handler test wants to spin
// requests with a token + JSON body, and each adding its own variant got
// ugly fast. Keep additions to this helper minimal — one responsibility.
func probeReqWithPath(r http.Handler, method, path, bearer string, body any) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	JustConfirmed(req, bearer)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

// JustConfirmed adds the receipt of somebody who has just confirmed who they
// are, if the session is a KnownSession.
func JustConfirmed(req *http.Request, bearer string) {
	session, _, _ := strings.Cut(bearer, ".")
	state, ok := proofStates.Load(session)
	if !ok {
		return
	}
	of := confirmation.Of{Session: session, State: state.(func() string)()}
	if receipt, _, err := confirmation.New(of, "password", time.Now()); err == nil {
		req.Header.Set(confirmation.Header, receipt)
	}
}

// proofStates has storage.UserRepo.ProofState by the id of a session that
// a test made.
var proofStates sync.Map

// KnownSession lets JustConfirmed make receipts for the session.
func KnownSession(t *testing.T, db *storage.DB, id, userID string) {
	proofStates.Store(id, func() string {
		state, _ := db.Users().ProofState(context.Background(), userID)
		return state
	})
	t.Cleanup(func() { proofStates.Delete(id) })
}

// testCtx returns a context suitable for test DB calls where the request
// context isn't handy (e.g. post-hoc assertions on what the handler wrote).
func testCtx() context.Context {
	return context.Background()
}

// mintSessionForTest seeds an auth_tokens row with kind='user_session'
// and returns its plaintext bearer. Replaces the old "issuer.IssueAccess"
// pattern: tests no longer mint JWTs, they mint sessions, exactly the
// way Login does in production.
func mintSessionForTest(t *testing.T, db *storage.DB, u *user.User) string {
	t.Helper()
	return mintSessionOf(t, db, u, optoken.UserSessionPrefix)
}

// mintSessionOf is mintSessionForTest for a session with this prefix.
func mintSessionOf(t *testing.T, db *storage.DB, u *user.User, prefix string) string {
	t.Helper()
	id, _, hash, plaintext, err := optoken.Generate(prefix)
	if err != nil {
		t.Fatalf("optoken.Generate: %v", err)
	}
	now := time.Now().UTC()
	s := &storage.UserSession{
		TokenID:       id,
		SecretHash:    hash,
		UserID:        u.ID,
		CreatedAt:     now,
		ExpiresAt:     now.Add(SessionHardTTL),
		IdleExpiresAt: now.Add(SessionIdleWindow),
	}
	if err := db.AuthTokens().CreateSession(context.Background(), s); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	KnownSession(t, db, id, u.ID)
	return plaintext
}

// mintBearerForUserID issues a session for userID and first creates that user
// if needed, as auth_tokens refers to it.
func mintBearerForUserID(t *testing.T, db *storage.DB, userID string, role user.Role) string {
	t.Helper()
	u := &user.User{
		ID:           userID,
		Username:     userID,
		PasswordHash: storagetest.PasswordHash(),
		Role:         role,
		CreatedAt:    time.Now().UTC(),
	}
	// Create is idempotent enough for tests — duplicate key just
	// means the user was seeded earlier in the same test, which is
	// fine.
	_ = db.Users().Create(context.Background(), u)
	return mintSessionForTest(t, db, u)
}

// Local test helpers that avoid importing storage_test (cross-package).

func seedUserForAPITest(t *testing.T, db *storage.DB, username string, role user.Role) *user.User {
	t.Helper()
	u := &user.User{
		ID:           "u-" + username,
		Username:     username,
		PasswordHash: storagetest.PasswordHash(),
		Role:         role,
		CreatedAt:    time.Now().UTC(),
	}
	if err := db.Users().Create(context.Background(), u); err != nil {
		t.Fatalf("seed user %q: %v", username, err)
	}
	return u
}

func seedProjectForAPITest(t *testing.T, db *storage.DB, slug string, creator *user.User) *storage.Project {
	t.Helper()
	p := &storage.Project{
		ID:        "prj-" + slug,
		Name:      slug,
		Slug:      slug,
		CreatedAt: time.Now().UTC(),
		CreatedBy: creator.ID,
	}
	if err := db.Projects().Create(context.Background(), p); err != nil {
		t.Fatalf("seed project %q: %v", slug, err)
	}
	return p
}

package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"github.com/WangYihang/Platypus/internal/user"
)

func wantTooShort(t *testing.T, w *httptest.ResponseRecorder) {
	t.Helper()
	const msg = "the password must have at least 8 characters"
	if w.Code != http.StatusBadRequest || !isAnswer(w.Code, w.Body.String(), msg) {
		t.Fatalf("answer = %d %s; want 400 %s", w.Code, w.Body.String(), msg)
	}
}

func wantStatus(t *testing.T, w *httptest.ResponseRecorder, want int) {
	t.Helper()
	if w.Code != want {
		t.Fatalf("answer = %d %s; want %d", w.Code, w.Body.String(), want)
	}
}

func TestPasswordLengthOfOthers(t *testing.T) {
	r, db := usersTestSetup(t)
	admin := tokenFor(t, db, user.RoleAdmin)
	create := func(password string) *httptest.ResponseRecorder {
		return probeReqWithPath(r, "POST", "/api/v1/users", admin,
			map[string]string{"username": "bob", "password": password, "role": "viewer"})
	}
	wantTooShort(t, create("1234567"))
	wantStatus(t, create("12345678"), http.StatusCreated)
	bob, err := db.Users().GetByUsername(testCtx(), "bob")
	if err != nil {
		t.Fatal(err)
	}
	wantTooShort(t, probeReqWithPath(r, "PATCH", "/api/v1/users/"+bob.ID, admin,
		map[string]string{"password": "7654321", "role": "operator"}))
	if got, err := db.Users().GetByID(testCtx(), bob.ID); err != nil || got.PasswordHash != bob.PasswordHash || got.Role != bob.Role {
		t.Errorf("the refused reset changed the user: %+v, %v", got, err)
	}
}

func TestPasswordLengthOfTheFirstAdmin(t *testing.T) {
	r, _ := authTestSetup(t)
	body := map[string]string{"secret": bootstrapSecret, "username": "root", "password": "1234567"}
	wantTooShort(t, jsonReq(t, r, "POST", "/api/v1/auth/bootstrap", body))
	body["password"] = "12345678"
	wantStatus(t, jsonReq(t, r, "POST", "/api/v1/auth/bootstrap", body), http.StatusOK)
}

// A short password from before the rule signs in, and its owner can change it.
func TestOldShortPasswordKeepsWorking(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("old"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	r, db, verifier, u, _ := passwordTestSetup(t)
	if err := db.Users().UpdatePasswordHash(testCtx(), u.ID, string(hash)); err != nil {
		t.Fatal(err)
	}
	r.POST("/login", NewAuthHandler(db, verifier, "unused").Login)
	wantStatus(t, jsonReq(t, r, "POST", "/login", map[string]string{"username": u.Username, "password": "old"}), http.StatusOK)

	tok := mintSessionFor(t, db, u)
	wantTooShort(t, passwordReq(r, tok, "old", "1234567"))
	wantStatus(t, passwordReq(r, tok, "old", "12345678"), http.StatusNoContent)
}

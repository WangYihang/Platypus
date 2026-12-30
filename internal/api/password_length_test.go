package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/user"
)

const uncommon = "a fig, a kite" // 13 characters

func wantTooShort(t *testing.T, w *httptest.ResponseRecorder) {
	t.Helper()
	wantRefused(t, w, "the password must have at least 12 characters")
}

func wantRefused(t *testing.T, w *httptest.ResponseRecorder, msg string) {
	t.Helper()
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
	wantTooShort(t, create("a fig, kite"))
	wantStatus(t, create(uncommon), http.StatusCreated)
	bob, err := db.Users().GetByUsername(testCtx(), "bob")
	if err != nil {
		t.Fatal(err)
	}
	wantTooShort(t, probeReqWithPath(r, "PATCH", "/api/v1/users/"+bob.ID, admin,
		map[string]string{"password": "a fig, dogs", "role": "operator"}))
	if got, err := db.Users().GetByID(testCtx(), bob.ID); err != nil || got.PasswordHash != bob.PasswordHash || got.Role != bob.Role {
		t.Errorf("the refused reset changed the user: %+v, %v", got, err)
	}
}

func TestPasswordLengthOfTheFirstAdmin(t *testing.T) {
	r, _ := authTestSetup(t)
	body := map[string]string{"secret": bootstrapSecret, "username": "root", "password": "a fig, kite"}
	wantTooShort(t, jsonReq(t, r, "POST", "/api/v1/auth/bootstrap", body))
	body["password"] = uncommon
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
	wantTooShort(t, passwordReq(r, tok, "old", "a fig, kite"))
	wantStatus(t, passwordReq(r, tok, "old", uncommon), http.StatusNoContent)
}

// A server from before the rule goes on with 8 characters, but no longer takes one
// of the most used passwords.
func TestPasswordsOfAnOlderServer(t *testing.T) {
	r, db := usersTestSetup(t)
	admin := tokenFor(t, db, user.RoleAdmin)
	if err := db.AdminSettings().Upsert(testCtx(), settings.KeyAuthMinPasswordLength, "8", "tester-admin", time.Now()); err != nil {
		t.Fatal(err)
	}
	create := func(name, password string) *httptest.ResponseRecorder {
		return probeReqWithPath(r, "POST", "/api/v1/users", admin,
			map[string]string{"username": name, "password": password, "role": "viewer"})
	}
	wantRefused(t, create("bob", "fig-kit"), "the password must have at least 8 characters")
	wantRefused(t, create("bob", "Password1"), user.ErrPasswordCommon.Error())
	wantRefused(t, create("bob-the-builder", "bob-the-builder"), user.ErrPasswordGuessable.Error())
	wantRefused(t, create("bob", strings.Repeat("fig ", 19)), user.ErrPasswordTooLong.Error())
	wantStatus(t, create("bob", "fig-kite"), http.StatusCreated)
}

// The forms say how many characters before anybody types.
func TestInfoTellsTheShortestPassword(t *testing.T) {
	r, db, verifier, u, _ := passwordTestSetup(t)
	r.GET("/info", NewAuthHandler(db, verifier, "unused").PublicInfo)
	for value, want := range map[string]string{"": `"min_password_length":12`, "20": `"min_password_length":20`} {
		if value != "" {
			if err := db.AdminSettings().Upsert(testCtx(), settings.KeyAuthMinPasswordLength, value, u.ID, time.Now()); err != nil {
				t.Fatal(err)
			}
		}
		if w := jsonReq(t, r, "GET", "/info", nil); !strings.Contains(w.Body.String(), want) {
			t.Errorf("setting %q: %s", value, w.Body.String())
		}
		if value == "" {
			continue
		}
		if err := db.AdminSettings().Delete(testCtx(), settings.KeyAuthMinPasswordLength); err != nil {
			t.Fatal(err)
		}
	}
}

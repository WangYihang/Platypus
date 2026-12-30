package access

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/utils/config"
)

const restorePath = "/api/v1/setup/restore"

type restoreAnswer struct {
	State, Problem, Key, Code string
	Received                  int64
	About                     *struct{ Hosts, Users int }
}

func (s *accessServer) restore(t *testing.T, method, path, key, body string, want int) (out restoreAnswer) {
	t.Helper()
	w := s.do(method, restorePath+path, key, body)
	if w.Code != want {
		t.Fatalf("%s %s: %d %s, want %d", method, path, w.Code, w.Body, want)
	}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return out
}

func start(secret string, size int) string {
	raw, _ := json.Marshal(map[string]any{"secret": secret, "size": size})
	return string(raw)
}

// emptyServer has no accounts. secret sets it up.
func emptyServer(t *testing.T) (s *accessServer, secret string) {
	t.Helper()
	dir := t.TempDir()
	cfg := &config.Options{DataDir: dir}
	db, err := storage.Open(cfg.DBPath())
	must(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = storage.EnsureSystemUser(t.Context(), db)
	must(t, err)
	s = &accessServer{db: db, dir: dir}
	s.run(t, dir, cfg)
	raw, err := os.ReadFile(filepath.Join(dir, "bootstrap.secret"))
	must(t, err)
	return s, strings.TrimSpace(string(raw))
}

// activities ends the activity log and returns its rows.
func (s *accessServer) activities(t *testing.T) string {
	t.Helper()
	activity.GetRecorder().Close() // writes what is waiting
	var stored strings.Builder
	rows, err := s.db.QueryContext(t.Context(), `SELECT action, outcome, COALESCE(meta, '') || COALESCE(error, '') FROM activities`)
	must(t, err)
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var action, outcome, rest string
		must(t, rows.Scan(&action, &outcome, &rest))
		stored.WriteString(action + " " + outcome + " " + rest + "\n")
	}
	must(t, rows.Err())
	return stored.String()
}

// Whoever guesses gets one row and has to wait; whoever has the secret does not.
func TestRefusedSetupsAreLimited(t *testing.T) {
	s, secret := emptyServer(t)
	guess := `{"secret":"guessed","username":"eve","password":"long enough now"}`
	s.restore(t, http.MethodGet, "", "guessed", "", http.StatusNotFound)
	s.restore(t, http.MethodPost, "", "", start("guessed", 10), http.StatusUnauthorized)
	s.restore(t, http.MethodPost, "/confirm", "guessed", "", http.StatusNotFound)
	var w *httptest.ResponseRecorder
	for range 60 {
		w = s.do(http.MethodPost, "/api/v1/auth/bootstrap", "", guess)
	}
	if w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") == "" {
		t.Errorf("%d %s", w.Code, w.Body)
	}
	if w := s.do(http.MethodPost, "/api/v1/auth/bootstrap", "", strings.Replace(guess, "guessed", secret, 1)); w.Code != http.StatusOK {
		t.Errorf("with the secret: %d %s", w.Code, w.Body)
	}
	if stored := s.activities(t); strings.Count(stored, " denied ") != 3 {
		t.Errorf("want one refusal of each kind in\n%s", stored)
	}
}

func TestRestoreOnANewServer(t *testing.T) {
	old, session := backupServer(t)
	if w := old.do(http.MethodPost, backupFile, session, passwords(accountPassword, backupPassword)); w.Code != http.StatusAccepted {
		t.Fatal(w.Body)
	}
	old.finished(t, session)
	file, err := os.ReadFile(filepath.Join(old.dir, ".backup-web", "platypus.tar.gz.age"))
	must(t, err)

	s, secret := emptyServer(t)
	s.restore(t, http.MethodPost, "", "", start("guessed", len(file)), http.StatusUnauthorized)
	if left, _ := filepath.Glob(filepath.Join(s.dir, ".backup-*")); len(left) != 0 {
		t.Errorf("a wrong secret left %v", left)
	}
	key := s.restore(t, http.MethodPost, "", "", start(secret, len(file)), http.StatusOK).Key
	s.restore(t, http.MethodPut, "/part?offset=0", "", string(file), http.StatusNotFound)
	s.restore(t, http.MethodPut, "/part?offset=0", key, string(file), http.StatusOK)
	if got := s.restore(t, http.MethodPut, "/part?offset=0", key, string(file), http.StatusConflict); got.Code == "" {
		t.Errorf("%+v", got)
	}
	if got := s.restore(t, http.MethodPost, "/unlock", key, `{"password":"wrong"}`, http.StatusOK); got.Problem != "wrong_password" || got.About != nil {
		t.Errorf("%+v", got)
	}
	got := s.restore(t, http.MethodPost, "/unlock", key, `{"password":"`+backupPassword+`"}`, http.StatusOK)
	for got.State == "checking" {
		got = s.restore(t, http.MethodGet, "", key, "", http.StatusOK)
	}
	if got.State != "ready" || got.About == nil || got.About.Hosts != 2 || got.About.Users < 1 {
		t.Fatalf("%+v", got)
	}
	s.restore(t, http.MethodPost, "/confirm", "guessed", "", http.StatusNotFound)
	s.restore(t, http.MethodPost, "/confirm", key, "", http.StatusOK)

	// From here on nobody makes an admin who would be lost.
	body, _ := json.Marshal(map[string]string{"secret": secret, "username": "eve", "password": "long enough now"})
	if w := s.do(http.MethodPost, "/api/v1/auth/bootstrap", "", string(body)); w.Code != http.StatusConflict {
		t.Errorf("made an admin meanwhile: %d %s", w.Code, w.Body)
	}
	s.restore(t, http.MethodDelete, "", key, "", http.StatusConflict)

	stored := s.activities(t)
	for _, in := range []string{"server.restore_upload", "server.restore_confirm"} {
		if !strings.Contains(stored, in) {
			t.Errorf("the activity log has no %s:\n%s", in, stored)
		}
	}
	for _, out := range []string{secret, key, backupPassword} {
		if strings.Contains(stored, out) {
			t.Error("the activity log has a secret")
		}
	}
}

// A server with an account is never replaced, whoever has its first secret.
func TestRestoreNeedsAServerWithoutAccounts(t *testing.T) {
	s, _ := backupServer(t)
	s.restore(t, http.MethodPost, "", "", start("any", 10), http.StatusConflict)
	var info struct {
		CanRestore bool `json:"can_restore"`
	}
	s.get(t, "/api/v1/auth/info", "", &info)
	if info.CanRestore {
		t.Error("offers to restore")
	}
}

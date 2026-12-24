package access

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
	"github.com/WangYihang/Platypus/internal/utils/config"
)

const (
	accountPassword = "of the account"
	backupPassword  = "of the backup file"
)

// backupServer has its database in its data directory, as a real one, and an
// administrator with a password.
func backupServer(t *testing.T) (s *accessServer, session string) {
	t.Helper()
	dir := t.TempDir()
	cfg := &config.Options{DataDir: dir}
	db, err := storage.Open(cfg.DBPath())
	must(t, err)
	t.Cleanup(func() { _ = db.Close() })
	s = newAccessServerOn(t, db, dir, cfg)
	hash, err := user.HashPassword(accountPassword)
	must(t, err)
	must(t, db.Users().UpdatePasswordHash(t.Context(), s.root.ID, hash))
	return s, s.sessionOf(t, s.root.ID)
}

const backupFile = "/api/v1/admin/backup/file"

func passwords(account, file string) string {
	raw, _ := json.Marshal(map[string]string{"account_password": account, "password": file})
	return string(raw)
}

// finished waits for the backup and returns its size.
func (s *accessServer) finished(t *testing.T, session string) int64 {
	t.Helper()
	for ctx := t.Context(); ctx.Err() == nil; time.Sleep(time.Millisecond) {
		var out struct {
			Job struct {
				State, Error string
				Bytes        int64
			}
		}
		s.get(t, backupFile, session, &out)
		if out.Job.State != "running" {
			if out.Job.State != "done" {
				t.Fatalf("%+v", out)
			}
			return out.Job.Bytes
		}
	}
	return 0
}

func (s *accessServer) link(t *testing.T, session string) string {
	t.Helper()
	w := s.do(http.MethodPost, backupFile+"/link", session, passwords(accountPassword, ""))
	var out struct{ Path string }
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || out.Path == "" {
		t.Fatalf("link: %d %s", w.Code, w.Body)
	}
	return out.Path
}

// download asks without a session, as a browser that saves a file does.
func (s *accessServer) download(path, bytes string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if bytes != "" {
		req.Header.Set("Range", "bytes="+bytes)
	}
	w := httptest.NewRecorder()
	s.engine.ServeHTTP(w, req)
	return w
}

func TestBackupFromTheWebUI(t *testing.T) {
	s, session := backupServer(t)
	for name, c := range map[string]struct {
		body string
		code int
	}{
		"a wrong password of the account": {passwords("wrong", backupPassword), http.StatusForbidden},
		"a short password of the backup":  {passwords(accountPassword, "elevenchars"), http.StatusBadRequest},
	} {
		if w := s.do(http.MethodPost, backupFile, session, c.body); w.Code != c.code {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	if w := s.do(http.MethodPost, backupFile, session, passwords(accountPassword, backupPassword)); w.Code != http.StatusAccepted {
		t.Fatal(w.Code, w.Body)
	}
	size := s.finished(t, session)

	if w := s.do(http.MethodPost, backupFile+"/link", session, passwords("wrong", "")); w.Code != http.StatusForbidden {
		t.Errorf("a link for a wrong password: %d", w.Code)
	}
	link := s.link(t, session)
	backedUp := func() bool {
		var last storage.LastBackup
		ok, err := s.db.State(t.Context(), storage.StateLastBackup, &last)
		must(t, err)
		return ok
	}
	if end := s.download(link, "-1"); end.Code != http.StatusPartialContent || backedUp() {
		t.Errorf("the end alone: %d, counts as a backup: %v", end.Code, backedUp())
	}
	start := s.download(link, "0-9")
	if start.Code != http.StatusPartialContent || backedUp() {
		t.Errorf("the start: %d, counts as a backup: %v", start.Code, backedUp())
	}
	rest := s.download(link, "10-")
	if got := int64(start.Body.Len() + rest.Body.Len()); got != size || !backedUp() {
		t.Errorf("%d of %d bytes, counts as a backup: %v", got, size, backedUp())
	}
	if head := start.Header(); !strings.Contains(head.Get("Content-Disposition"), ".tar.gz.age") || head.Get("Cache-Control") != "no-store" {
		t.Errorf("%v", head)
	}
	s.noPasswords(t)

	if w := s.do(http.MethodDelete, backupFile, session, ""); w.Code != http.StatusNoContent {
		t.Errorf("delete: %d %s", w.Code, w.Body)
	}
	if w := s.download(link, ""); w.Code != http.StatusNotFound {
		t.Errorf("after it was deleted: %d", w.Code)
	}
}

// noPasswords looks for the passwords in the data directory, where the
// database with the activity log is too.
func (s *accessServer) noPasswords(t *testing.T) {
	t.Helper()
	var rows []string
	for len(rows) < 7 { // the log is written in the background
		all, _, err := s.db.Activities().List(t.Context(), storage.ActivityFilter{Categories: []string{storage.CategoryAdmin}, Limit: 50})
		must(t, err)
		rows = nil
		for _, a := range all {
			rows = append(rows, strings.Join([]string{a.Action, a.Outcome, a.ActorIP, a.Meta, a.Error}, " "))
		}
	}
	log := strings.Join(rows, "\n")
	for _, want := range []string{"backup.start success", "backup.start denied", "backup.done success", "backup.link denied", "backup.link success", "backup.download success 192.0.2.1"} {
		if !strings.Contains(log, want) {
			t.Errorf("no row %q in\n%s", want, log)
		}
	}
	if n := strings.Count(log, "backup.download"); n != 1 {
		t.Errorf("%d rows for the downloads from one address", n)
	}
	files, err := filepath.Glob(filepath.Join(s.dir, "*"))
	must(t, err)
	web, err := filepath.Glob(filepath.Join(s.dir, ".backup-web", "*"))
	must(t, err)
	if len(web) == 0 {
		t.Error("where is the backup?")
	}
	for _, path := range append(files, web...) {
		if raw, err := os.ReadFile(path); err == nil && (strings.Contains(string(raw), backupPassword) || strings.Contains(string(raw), accountPassword)) {
			t.Errorf("%s has a password", path)
		}
	}
}

// The link stands for the session: it ends with it, and with the role.
func TestBackupLinkEndsWithTheSession(t *testing.T) {
	s, session := backupServer(t)
	if w := s.do(http.MethodPost, backupFile, session, passwords(accountPassword, backupPassword)); w.Code != http.StatusAccepted {
		t.Fatal(w.Code, w.Body)
	}
	s.finished(t, session)
	link := s.link(t, session)
	if w := s.do(http.MethodPost, "/api/v1/auth/logout", session, ""); w.Code >= 300 {
		t.Fatal(w.Code, w.Body)
	}
	if w := s.download(link, ""); w.Code != http.StatusUnauthorized {
		t.Errorf("after signing out: %d", w.Code)
	}

	link = s.link(t, s.sessionOf(t, s.root.ID))
	_, err := s.db.ExecContext(t.Context(), `UPDATE users SET role = 'operator' WHERE id = ?`, s.root.ID)
	must(t, err)
	if w := s.download(link, ""); w.Code != http.StatusForbidden {
		t.Errorf("without the role: %d", w.Code)
	}
}

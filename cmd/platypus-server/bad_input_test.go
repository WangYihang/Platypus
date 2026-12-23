package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// signedInAdmin adds an administrator and a project to the server's
// database and returns the project's id and the administrator's token.
func signedInAdmin(t *testing.T, db *storage.DB, engine http.Handler) (project, token string) {
	t.Helper()
	user.SetPasswordHashCostForTest(t, bcrypt.MinCost)
	ctx := t.Context()
	hash, err := user.HashPassword("correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Users().Create(ctx, &user.User{ID: "u-root", Username: "root", PasswordHash: hash, Role: user.RoleAdmin, CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	p, err := storage.EnsureDefaultProject(ctx, db, "u-root")
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"username":"root","password":"correct horse"}`)))
	var out struct {
		Token string `json:"session_token"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || out.Token == "" {
		t.Fatalf("login: %d %s", w.Code, w.Body)
	}
	return p.ID, out.Token
}

func get(engine http.Handler, path, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.URL.Path, req.URL.RawQuery, _ = strings.Cut(path, "?")
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)
	return w
}

// A NUL or a byte that is not UTF-8 in the path or the query is the
// caller's mistake on every route, and so is a cursor nobody gave out.
func TestBadTextIsABadRequest(t *testing.T) {
	db, engine, routes := routeServer(t)
	project, token := signedInAdmin(t, db, engine)
	for route := range routes {
		method, path, _ := strings.Cut(route, " ")
		if method != http.MethodGet {
			continue
		}
		var bad []string
		path = strings.ReplaceAll(path, ":pid", project)
		for _, text := range []string{"a\x00b", "\xff"} {
			if strings.ContainsAny(path, ":*") {
				bad = append(bad, anyRouteParam.ReplaceAllLiteralString(path, text))
			}
		}
		good := anyRouteParam.ReplaceAllString(path, "x")
		bad = append(bad, good+"?q=a%00b", good+"?q=%ff", good+"?%00=1")
		for _, p := range bad {
			if w := get(engine, p, token); w.Code != http.StatusBadRequest {
				t.Errorf("GET %q: %d", p, w.Code)
			}
		}
	}
	for _, p := range []string{"/api/v1/activities", "/api/v1/projects/" + project + "/activities"} {
		for _, cursor := range []string{"junk!", "YQ", "MXxh"} {
			w := get(engine, p+"?cursor="+cursor, token)
			if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), `"invalid cursor"`) {
				t.Errorf("%s with cursor %s: %d %s", p, cursor, w.Code, w.Body)
			}
		}
	}
	if w := get(engine, "/api/v1/projects/"+project+"/activities?q=%E4%B8%BB%E6%9C%BA", token); w.Code != http.StatusOK {
		t.Errorf("a search in another script: %d %s", w.Code, w.Body)
	}
}

// databaseText is what the errors of SQLite say.
var databaseText = regexp.MustCompile(`(?i)sql|no such (table|column)|constraint failed|zz_`)

// When the database fails, the answer does not say what it said.
func TestAnswersCarryNoDatabaseText(t *testing.T) {
	db, engine, routes := routeServer(t)
	project, token := signedInAdmin(t, db, engine)
	// What it takes to sign in and to find the project stays.
	keep := map[string]bool{"users": true, "projects": true, "project_members": true, "roles": true, "role_permissions": true,
		"permissions": true, "user_sessions": true, "sessions": true}
	rows, err := db.QueryContext(t.Context(), `SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'`)
	if err != nil {
		t.Fatal(err)
	}
	tables := names(t, rows)
	for _, name := range tables {
		if !keep[name] && !strings.Contains(name, "token") && !strings.Contains(name, "_fts") {
			if _, err := db.ExecContext(t.Context(), `ALTER TABLE "`+name+`" RENAME TO "zz_`+name+`"`); err != nil {
				t.Logf("%s stays: %v", name, err)
			}
		}
	}
	failed := 0
	for route := range routes {
		method, path, _ := strings.Cut(route, " ")
		if method != http.MethodGet || !strings.HasPrefix(path, "/api/") {
			continue
		}
		path = anyRouteParam.ReplaceAllString(strings.ReplaceAll(path, ":pid", project), "x")
		w := get(engine, path, token)
		if w.Code == http.StatusInternalServerError {
			failed++
		}
		if w.Code >= 400 && databaseText.MatchString(w.Body.String()) {
			t.Errorf("GET %s: %d %s", path, w.Code, w.Body)
		}
	}
	if failed < 10 {
		t.Errorf("only %d routes met the broken database", failed)
	}
}

func names(t *testing.T, rows *sql.Rows) []string {
	t.Helper()
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		out = append(out, n)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

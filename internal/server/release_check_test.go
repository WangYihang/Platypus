package server

import (
	"crypto/ed25519"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/releases"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/pkg/version"
)

func TestReleaseCheckAsksOnceADay(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	release := []byte(`{"version":"v2.2.0","schema":130,"schema_requires":65,"secure_from":"v2.1.1"}`)
	asked, down, noFile := 0, false, false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case down:
			asked++
			http.Error(w, "", http.StatusBadGateway)
		case strings.HasSuffix(r.URL.Path, "/releases"):
			asked++
			_, _ = w.Write([]byte(`[{"tag_name":"v2.2.0"}]`))
		case noFile:
			http.Error(w, "", http.StatusBadGateway)
		case strings.HasSuffix(r.URL.Path, ".sig"):
			_, _ = w.Write(ed25519.Sign(priv, release))
		default:
			_, _ = w.Write(release)
		}
	}))
	defer srv.Close()
	defer func(url, key string) { releases.APIURL, releases.PublicKey = url, key }(releases.APIURL, releases.PublicKey)
	releases.APIURL, releases.PublicKey = srv.URL, base64.StdEncoding.EncodeToString(pub)

	db, err := storage.Open(filepath.Join(t.TempDir(), "platypus.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	admin, err := storage.EnsureSystemUser(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	reg := settings.New(db, nil)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	check := func(after time.Duration, wantAsked int) {
		t.Helper()
		now = now.Add(after)
		// A new one each time, as after a restart.
		(&releaseCheck{db: db, settings: reg, releaseURL: srv.URL, running: "v2.1.0", now: func() time.Time { return now }}).checkIfDue(t.Context())
		if asked != wantAsked {
			t.Fatalf("asked %d times, want %d", asked, wantAsked)
		}
	}
	check(0, 1)
	var known storage.NewVersion
	if _, err := db.State(t.Context(), storage.StateNewVersion, &known); err != nil || known.Version != "v2.2.0" || known.SecureFrom != "v2.1.1" {
		t.Fatalf("%+v, %v", known, err)
	}
	check(releaseCheckEvery-time.Second, 1)
	down = true
	check(time.Second, 2)
	check(time.Hour, 2)
	if _, err := db.State(t.Context(), storage.StateNewVersion, &known); err != nil || known.Version != "v2.2.0" {
		t.Errorf("a failure forgets the answer: %+v, %v", known, err)
	}
	version.Edition = "example.1"
	check(releaseCheckEvery, 2)
	version.Edition = ""
	down, noFile = false, true
	check(releaseCheckEvery, 3)
	if _, err := db.State(t.Context(), storage.StateNewVersion, &known); err != nil || known.SecureFrom != "v2.1.1" {
		t.Errorf("without release.json the security fix is forgotten: %+v, %v", known, err)
	}
	if err := reg.Set(t.Context(), settings.KeyNewVersionNotice, "false", admin); err != nil {
		t.Fatal(err)
	}
	check(releaseCheckEvery, 3)
}

package vulnerabilities

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
)

type switches struct{ on, download bool }

func (s *switches) VulnerabilitiesEnabled() bool  { return s.on }
func (s *switches) VulnerabilitiesDownload() bool { return s.download }

// site answers for the hosts of all sources.
type site struct {
	file  string
	etag  string
	asked int
	down  bool
}

func (s *site) RoundTrip(r *http.Request) (*http.Response, error) {
	w := httptest.NewRecorder()
	s.asked++
	switch body, err := os.ReadFile(s.file); {
	case err != nil || s.down || r.URL.String() != SourceOf("debian").URL:
		w.WriteHeader(http.StatusBadGateway)
	case r.Header.Get("If-None-Match") == s.etag:
		w.WriteHeader(http.StatusNotModified)
	default:
		w.Header().Set("ETag", s.etag)
		_, _ = w.Write(body)
	}
	return w.Result(), nil
}

func TestUpdater(t *testing.T) {
	db := storagetest.OpenDB(t)
	ctx := context.Background()
	hosts := storagetest.SeedFleet(t, db, 1, 5).Hosts[0]
	repo, project := db.Vulnerabilities(), hosts[0].ProjectID
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	installed := func(h *storage.Host, system, version string, packages ...Package) {
		t.Helper()
		_, err := db.ExecContext(ctx, `UPDATE hosts SET platform = ?, platform_version = ? WHERE id = ?`, system, version, h.ID)
		must(err)
		if packages == nil {
			return
		}
		raw, _ := json.Marshal(map[string]any{"items": packages})
		must(db.HostLists().Save(ctx, storage.HostListPackages, &storage.HostSnapshot{HostID: h.ID, ProjectID: project, Payload: raw, ContentHash: fmt.Sprint(packages), CollectedAtUnix: 1, UpdatedAtUnix: 1}))
	}
	ssl := Package{Name: "libssl3", Version: "3.0.1-1", Source: "openssl"}
	installed(hosts[0], "debian", "12.5", ssl)
	installed(hosts[1], "debian", "12.5", Package{Name: "openssl", Version: "3.0.1-1"})
	installed(hosts[2], "slackware", "15", ssl)
	installed(hosts[3], "debian", "12.5")
	installed(hosts[4], "debian", "12.1", ssl)

	dir, web := t.TempDir(), &site{etag: `"1"`}
	publish := func(records map[string]string) {
		t.Helper()
		web.file = zipOf(t, records)
	}
	publish(map[string]string{"DEBIAN-CVE-1": affected("CVE-1", "Debian:12", "openssl", fixedIn("3.0.2-1"), "")})
	now, set := time.Unix(2_000_000_000, 0), &switches{download: true}
	u := NewUpdater(db, set, &http.Client{Transport: web}, dir, nil)
	u.now = func() time.Time { return now }
	sweep := func() { t.Helper(); must(u.Sweep(ctx)) }
	found := func() string {
		t.Helper()
		list, _, err := repo.List(ctx, storage.AllHosts(), storage.VulnerabilityFilter{ProjectID: project}, false, storage.PageOpts{})
		must(err)
		var out []string
		for _, v := range list {
			out = append(out, fmt.Sprintf("%s %s %d since %d", v.ID, v.Fixed, v.Hosts, v.Since))
		}
		return strings.Join(out, ", ")
	}
	check := func(what, got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("%s: %q, want %q", what, got, want)
		}
	}
	problem := func() string {
		t.Helper()
		all, err := repo.Sources(ctx)
		must(err)
		return all["debian"].Error
	}

	sweep()
	if web.asked != 0 {
		t.Fatal("it asks although it is off")
	}
	set.on = true
	sweep()
	check("first", found(), "CVE-1 3.0.2-1 2 since 0")
	states, err := repo.States(ctx, storage.AllHosts(), project)
	must(err)
	check("states", fmt.Sprint(states), "map[compared:2 never:1 no_data:1 old_plugin:1]")
	sweep()
	if web.asked != 1 {
		t.Errorf("asked %d times in a minute", web.asked)
	}

	// A new one, and one that got a repair, count from now on.
	web.etag = `"2"`
	publish(map[string]string{
		"DEBIAN-CVE-1": affected("CVE-1", "Debian:12", "openssl", fixedIn("3.0.2-1"), ""),
		"DEBIAN-CVE-2": affected("CVE-2", "Debian:12", "openssl", since0, ""),
	})
	now = now.Add(25 * time.Hour)
	second := now.Unix()
	sweep()
	check("second", found(), fmt.Sprintf("CVE-1 3.0.2-1 2 since 0, CVE-2  2 since %d", second))
	installed(hosts[0], "debian", "12.5", Package{Name: "libssl3", Version: "3.0.2-1", Source: "openssl"})
	sweep()
	check("after an update of a host", found(), fmt.Sprintf("CVE-2  2 since %d, CVE-1 3.0.2-1 1 since 0", second))

	// A failure keeps what there is and is tried again after an hour.
	web.down, now = true, now.Add(25*time.Hour)
	sweep()
	check("failure", problem(), "download: "+"osv-vulnerabilities.storage.googleapis.com answered 502 Bad Gateway")
	web.down, now = false, now.Add(61*time.Minute)
	sweep()
	check("not modified", problem(), "")
	check("kept", found(), fmt.Sprintf("CVE-2  2 since %d, CVE-1 3.0.2-1 1 since 0", second))

	if _, err := os.Stat(filepath.Join(dir, "downloaded", "debian.zip")); err != nil {
		t.Error(err)
	}

	// Without downloads a copied file is read; a broken one changes nothing.
	set.download = false
	asked := web.asked
	must(os.WriteFile(filepath.Join(dir, "debian.zip"), []byte("no zip"), 0o600))
	sweep()
	if problem() == "" || found() == "" {
		t.Errorf("a broken file: %q, %q", problem(), found())
	}
	publish(map[string]string{"DEBIAN-CVE-3": affected("CVE-3", "Debian:12", "openssl", since0, "")})
	copied, err := os.Open(web.file)
	must(err)
	to, err := os.Create(filepath.Join(dir, "debian.zip"))
	must(err)
	_, err = io.Copy(to, copied)
	must(err)
	must(to.Close())
	now = now.Add(48 * time.Hour)
	sweep()
	check("copied", found()+problem(), fmt.Sprintf("CVE-3  2 since %d", now.Unix()))
	if web.asked != asked {
		t.Error("it asks although downloads are off")
	}

	must(db.InventoryPolicies().Put(ctx, &storage.InventoryPolicy{ProjectID: project, Mode: storage.InventoryModeDisabled}))
	sweep()
	c, err := repo.Check(ctx, hosts[0].ID)
	must(err)
	check("policy", c.State, storage.VulnerabilitiesOff)
	set.on = false
	sweep()
	if files, err := filepath.Glob(filepath.Join(dir, "*")); err != nil || len(files) != 1 || filepath.Base(files[0]) != "debian.zip" {
		t.Errorf("turned off, only the copied file stays: %v, %v", files, err)
	}
	if all, err := repo.Sources(ctx); err != nil || len(all) != 0 {
		t.Errorf("turned off: %v, %v", all, err)
	}
}

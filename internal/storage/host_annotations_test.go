package storage_test

import (
	"context"
	"errors"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

func TestHostAnnotations_Note(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	admin := seedUser(t, db, "admin", user.RoleAdmin)
	proj := seedProject(t, db, "p1", "Project 1", admin)
	h := seedHost(t, db, proj.ID, "m1")
	repo := db.HostAnnotations()

	// Absent note reads as the zero value, not an error.
	got, err := repo.Note(ctx, h.ID)
	if err != nil {
		t.Fatalf("Note (absent): %v", err)
	}
	if got != (storage.HostNote{}) {
		t.Fatalf("absent note = %+v, want zero", got)
	}

	if err := repo.SetNote(ctx, h.ID, proj.ID, "do not reboot", admin.ID, 1000); err != nil {
		t.Fatalf("SetNote: %v", err)
	}
	got, err = repo.Note(ctx, h.ID)
	if err != nil {
		t.Fatalf("Note: %v", err)
	}
	if got.Note != "do not reboot" || got.UpdatedBy != admin.ID || got.UpdatedAtUnix != 1000 {
		t.Fatalf("note = %+v", got)
	}

	// Overwrite replaces the note and records the new author/time.
	if err := repo.SetNote(ctx, h.ID, proj.ID, "domain controller", "u2", 2000); err != nil {
		t.Fatalf("SetNote overwrite: %v", err)
	}
	got, _ = repo.Note(ctx, h.ID)
	if got.Note != "domain controller" || got.UpdatedBy != "u2" || got.UpdatedAtUnix != 2000 {
		t.Fatalf("overwritten note = %+v", got)
	}
}

func TestHostAnnotations_Tags(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	admin := seedUser(t, db, "admin", user.RoleAdmin)
	proj := seedProject(t, db, "p1", "Project 1", admin)
	h := seedHost(t, db, proj.ID, "m1")
	repo := db.HostAnnotations()

	if err := repo.SetTag(ctx, h.ID, proj.ID, "role", "dc", admin.ID, 10); err != nil {
		t.Fatalf("SetTag: %v", err)
	}
	if err := repo.SetTag(ctx, h.ID, proj.ID, "do-not-reboot", "", admin.ID, 11); err != nil {
		t.Fatalf("SetTag bare: %v", err)
	}
	tags, err := repo.Tags(ctx, h.ID)
	if err != nil {
		t.Fatalf("Tags: %v", err)
	}
	// Ordered by key: "do-not-reboot" then "role".
	if len(tags) != 2 || tags[0].Key != "do-not-reboot" || tags[0].Value != "" || tags[1].Key != "role" || tags[1].Value != "dc" {
		t.Fatalf("tags = %+v", tags)
	}

	// Re-tagging a key replaces its value.
	if err := repo.SetTag(ctx, h.ID, proj.ID, "role", "web", "u2", 12); err != nil {
		t.Fatalf("SetTag retag: %v", err)
	}
	tags, _ = repo.Tags(ctx, h.ID)
	if len(tags) != 2 || tags[1].Key != "role" || tags[1].Value != "web" || tags[1].CreatedBy != "u2" {
		t.Fatalf("after retag = %+v", tags)
	}

	// Delete reports whether a row went.
	removed, err := repo.DeleteTag(ctx, h.ID, "role")
	if err != nil || !removed {
		t.Fatalf("DeleteTag: removed=%v err=%v", removed, err)
	}
	if removed, _ := repo.DeleteTag(ctx, h.ID, "role"); removed {
		t.Fatal("second DeleteTag reported a removal")
	}
}

func TestHostAnnotations_HostIDsByTag(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	admin := seedUser(t, db, "admin", user.RoleAdmin)
	proj := seedProject(t, db, "p1", "Project 1", admin)
	a := seedHost(t, db, proj.ID, "a")
	b := seedHost(t, db, proj.ID, "b")
	c := seedHost(t, db, proj.ID, "c")
	repo := db.HostAnnotations()

	for _, s := range []struct {
		host, value string
	}{{a.ID, "dc"}, {b.ID, "dc"}, {c.ID, "web"}} {
		if err := repo.SetTag(ctx, s.host, proj.ID, "role", s.value, admin.ID, 1); err != nil {
			t.Fatalf("SetTag %s: %v", s.host, err)
		}
	}

	// Empty value matches any value for the key.
	ids, err := repo.HostIDsByTag(ctx, proj.ID, "role", "")
	if err != nil {
		t.Fatalf("HostIDsByTag any: %v", err)
	}
	if len(ids) != 3 {
		t.Fatalf("role=* ids = %v, want 3", ids)
	}

	// A value matches exactly.
	ids, _ = repo.HostIDsByTag(ctx, proj.ID, "role", "dc")
	if len(ids) != 2 {
		t.Fatalf("role=dc ids = %v, want 2 (a,b)", ids)
	}

	// An unknown key matches nothing (and is not an error).
	ids, err = repo.HostIDsByTag(ctx, proj.ID, "nope", "")
	if err != nil || len(ids) != 0 {
		t.Fatalf("unknown key = %v, %v", ids, err)
	}

	// An archived host keeps its tags but is no longer listed.
	if err := db.Hosts().Archive(ctx, b.ID, admin.ID, "decommissioned", time.Now()); err != nil {
		t.Fatalf("Archive: %v", err)
	}
	ids, err = repo.HostIDsByTag(ctx, proj.ID, "role", "dc")
	if err != nil {
		t.Fatalf("HostIDsByTag after archive: %v", err)
	}
	if len(ids) != 1 || ids[0] != a.ID {
		t.Fatalf("role=dc after archiving b = %v, want [%s]", ids, a.ID)
	}
}

// ListByProjectTagged keeps the hosts carrying every tag filter (AND),
// in SQL, and TagsByProject returns every host's tags in one query.
func TestHostAnnotations_ListByProjectTagged(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	admin := seedUser(t, db, "admin", user.RoleAdmin)
	proj := seedProject(t, db, "p1", "Project 1", admin)
	other := seedProject(t, db, "p2", "Project 2", admin)
	a := seedHost(t, db, proj.ID, "a")
	b := seedHost(t, db, proj.ID, "b")
	c := seedHost(t, db, proj.ID, "c")
	o := seedHost(t, db, other.ID, "o")
	repo := db.HostAnnotations()
	for _, s := range []struct {
		host, project, key, value string
	}{
		{a.ID, proj.ID, "env", "prod"}, {a.ID, proj.ID, "role", "dc"},
		{b.ID, proj.ID, "env", "prod"}, {b.ID, proj.ID, "role", ""},
		{c.ID, proj.ID, "env", "dev"},
		{o.ID, other.ID, "env", "prod"},
	} {
		if err := repo.SetTag(ctx, s.host, s.project, s.key, s.value, admin.ID, 1); err != nil {
			t.Fatalf("SetTag: %v", err)
		}
	}
	names := map[string]string{a.ID: "a", b.ID: "b", c.ID: "c", o.ID: "o"}
	list := func(tags ...storage.TagFilter) string {
		t.Helper()
		hosts, err := db.Hosts().ListByProjectTagged(ctx, proj.ID, tags)
		if err != nil {
			t.Fatalf("ListByProjectTagged %v: %v", tags, err)
		}
		var out []string
		for _, h := range hosts {
			out = append(out, names[h.ID])
		}
		sort.Strings(out)
		return strings.Join(out, ",")
	}
	for _, tc := range []struct {
		name string
		tags []storage.TagFilter
		want string
	}{
		{"no filter", nil, "a,b,c"},
		{"key, any value", []storage.TagFilter{{Key: "env"}}, "a,b,c"},
		{"key=value", []storage.TagFilter{{Key: "env", Value: "prod"}}, "a,b"},
		{"bare key matches", []storage.TagFilter{{Key: "role"}}, "a,b"},
		{"two tags (AND)", []storage.TagFilter{{Key: "env", Value: "prod"}, {Key: "role", Value: "dc"}}, "a"},
		{"two tags, no host has both", []storage.TagFilter{{Key: "env", Value: "dev"}, {Key: "role"}}, ""},
		{"case-sensitive", []storage.TagFilter{{Key: "ENV"}}, ""},
		{"unknown key", []storage.TagFilter{{Key: "nope"}}, ""},
	} {
		if got := list(tc.tags...); got != tc.want {
			t.Errorf("%s: hosts = %q, want %q", tc.name, got, tc.want)
		}
	}
	// Archived hosts stay out, filter or not.
	if err := db.Hosts().Archive(ctx, b.ID, admin.ID, "gone", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if got := list(storage.TagFilter{Key: "env", Value: "prod"}); got != "a" {
		t.Errorf("after archiving b: hosts = %q, want a", got)
	}

	byHost, err := repo.TagsByProject(ctx, proj.ID)
	if err != nil {
		t.Fatalf("TagsByProject: %v", err)
	}
	if len(byHost) != 3 || len(byHost[a.ID]) != 2 || byHost[a.ID][0].Key != "env" || byHost[a.ID][1].Key != "role" || byHost[o.ID] != nil {
		t.Fatalf("TagsByProject = %+v", byHost)
	}
}

// Deleting a host cascades its annotations away.
func TestHostAnnotations_CascadeOnHostDelete(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	admin := seedUser(t, db, "admin", user.RoleAdmin)
	proj := seedProject(t, db, "p1", "Project 1", admin)
	h := seedHost(t, db, proj.ID, "m1")
	repo := db.HostAnnotations()
	if err := repo.SetNote(ctx, h.ID, proj.ID, "n", admin.ID, 1); err != nil {
		t.Fatal(err)
	}
	if err := repo.SetTag(ctx, h.ID, proj.ID, "k", "v", admin.ID, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM hosts WHERE id = ?`, h.ID); err != nil {
		t.Fatalf("delete host: %v", err)
	}
	if n, _ := repo.Note(ctx, h.ID); n != (storage.HostNote{}) {
		t.Errorf("note survived host delete: %+v", n)
	}
	if tags, _ := repo.Tags(ctx, h.ID); len(tags) != 0 {
		t.Errorf("tags survived host delete: %+v", tags)
	}
}

// A host that takes over a conflicting one keeps its id, so its notes
// and tags survive the replacement.
func TestHostAnnotations_KeptOnReplace(t *testing.T) {
	f := newConflictFixture(t)
	repo := f.db.HostAnnotations()
	if err := repo.SetNote(f.ctx, f.victim.ID, f.proj.ID, "do not reboot", f.admin.ID, 5); err != nil {
		t.Fatal(err)
	}
	if err := repo.SetTag(f.ctx, f.victim.ID, f.proj.ID, "role", "dc", f.admin.ID, 5); err != nil {
		t.Fatal(err)
	}

	h := f.enroll(t, "agent-new", "m-victim", "m-victim", storage.HostApprovalPending)
	if _, err := f.db.Hosts().ReplaceWithConflicting(f.ctx, storage.HostReplace{ConflictingID: h.ID, TargetID: f.victim.ID, ByUser: f.admin.ID, Reason: "reinstalled", At: time.Now()}); err != nil {
		t.Fatalf("ReplaceWithConflicting: %v", err)
	}

	note, err := repo.Note(f.ctx, f.victim.ID)
	if err != nil || note.Note != "do not reboot" {
		t.Fatalf("note after replace = %+v, %v", note, err)
	}
	tags, err := repo.Tags(f.ctx, f.victim.ID)
	if err != nil || len(tags) != 1 || tags[0].Key != "role" || tags[0].Value != "dc" {
		t.Fatalf("tags after replace = %+v, %v", tags, err)
	}
}

func TestHostAnnotations_TagOnHosts(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	admin := seedUser(t, db, "admin", user.RoleAdmin)
	proj := seedProject(t, db, "p1", "Project 1", admin)
	other := seedProject(t, db, "p2", "Project 2", admin)
	a, b := seedHost(t, db, proj.ID, "a"), seedHost(t, db, proj.ID, "b")
	foreign, archived := seedHost(t, db, other.ID, "f"), seedHost(t, db, proj.ID, "z")
	if err := db.Hosts().Archive(ctx, archived.ID, admin.ID, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	repo := db.HostAnnotations()
	tagsOf := func(h *storage.Host) string {
		t.Helper()
		tags, err := repo.Tags(ctx, h.ID)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, tag := range tags {
			out = append(out, tag.Key+"="+tag.Value+" by "+tag.CreatedBy)
		}
		return strings.Join(out, ",")
	}
	if err := repo.SetTag(ctx, a.ID, proj.ID, "env", "prod", "first", 1); err != nil {
		t.Fatal(err)
	}
	both := []string{a.ID, b.ID}

	// A host that has the tag already is not changed.
	if n, err := repo.SetTagOnHosts(ctx, proj.ID, both, "env", "prod", "bulk", 2); err != nil || n != 1 {
		t.Fatalf("set: n=%d err=%v, want 1 changed", n, err)
	}
	if got := tagsOf(a) + ";" + tagsOf(b); got != "env=prod by first;env=prod by bulk" {
		t.Fatalf("tags = %q", got)
	}
	// Another project's host, an archived one or an unknown one: nobody changes.
	for _, bad := range []string{foreign.ID, archived.ID, "nope"} {
		ids := append([]string{bad}, both...)
		if _, err := repo.SetTagOnHosts(ctx, proj.ID, ids, "env", "dev", "bulk", 3); !errors.Is(err, storage.ErrNotFound) {
			t.Fatalf("set with %s: %v, want ErrNotFound", bad, err)
		}
		if _, err := repo.DeleteTagOnHosts(ctx, proj.ID, ids, "env"); !errors.Is(err, storage.ErrNotFound) {
			t.Fatalf("delete with %s: %v, want ErrNotFound", bad, err)
		}
	}
	if got := tagsOf(a) + ";" + tagsOf(b) + ";" + tagsOf(foreign); got != "env=prod by first;env=prod by bulk;" {
		t.Fatalf("tags after refused calls = %q", got)
	}
	if n, err := repo.SetTagOnHosts(ctx, proj.ID, both, "env", "dev", "bulk", 4); err != nil || n != 2 {
		t.Fatalf("replace: n=%d err=%v, want 2 changed", n, err)
	}
	if _, err := repo.DeleteTag(ctx, a.ID, "env"); err != nil {
		t.Fatal(err)
	}
	if n, err := repo.DeleteTagOnHosts(ctx, proj.ID, both, "env"); err != nil || n != 1 {
		t.Fatalf("delete: n=%d err=%v, want 1 changed", n, err)
	}
	if got := tagsOf(a) + tagsOf(b); got != "" {
		t.Fatalf("tags after delete = %q", got)
	}
}

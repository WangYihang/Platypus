package storage_test

import (
	"context"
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
// and tags survive the replacement (#487).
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
	if _, err := f.db.Hosts().ReplaceWithConflicting(f.ctx, h.ID, f.victim.ID, f.admin.ID, "reinstalled", time.Now().UTC()); err != nil {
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

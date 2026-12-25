package storage_test

import (
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// A person who made join keys and tokens can be deleted. What they made stays,
// as it belongs to the project.
func TestDeleteUserKeepsEnrollment(t *testing.T) {
	db := newTestDB(t)
	ctx := t.Context()
	if _, err := storage.EnsureSystemUser(ctx, db); err != nil {
		t.Fatal(err)
	}
	owner, leaver := seedUser(t, db, "owner", user.RoleAdmin), seedUser(t, db, "leaver", user.RoleViewer)
	proj := seedProject(t, db, "p", "P", owner)
	newJoinKey(t, db, proj, leaver, "plt_theirs", 5, storage.JoinKey{})
	newJoinKey(t, db, proj, owner, "plt_other", 5, storage.JoinKey{})
	seedEnrollmentToken(t, db, "plt_plain", proj.ID, leaver.ID, []byte("secret"), time.Hour, 1)
	if err := db.EnrollmentTokens().Revoke(ctx, "plt_plain", leaver.ID, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	madeBy := func(id string) []*storage.JoinToken {
		t.Helper()
		keys, _, err := db.EnrollmentTokens().JoinKeys(ctx, proj.ID, storage.JoinKeyFilter{MadeBy: id}, storage.PageOpts{})
		if err != nil {
			t.Fatal(err)
		}
		return keys
	}
	if keys := madeBy(leaver.ID); len(keys) != 1 || keys[0].TokenID != "plt_theirs" {
		t.Fatalf("keys of the person: %+v", keys)
	}
	if err := db.Users().DeleteKeepAdmins(ctx, leaver.ID, adminPerm, nil); err != nil {
		t.Fatal(err)
	}
	if keys := madeBy(storage.SystemUserID); len(keys) != 1 || keys[0].TokenID != "plt_theirs" {
		t.Errorf("keys after the person was deleted: %+v", keys)
	}
	if keys := madeBy(owner.ID); len(keys) != 1 {
		t.Errorf("keys of somebody else: %+v", keys)
	}
}

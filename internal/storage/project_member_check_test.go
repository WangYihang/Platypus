package storage_test

import (
	"errors"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// The check of a changed member sees what they have at that moment, and a
// membership that has ended counts as none.
func TestChangeMemberIsChecked(t *testing.T) {
	db, ctx := newTestDB(t), t.Context()
	lee := seedUser(t, db, "lee", user.RoleViewer).ID
	project := seedProject(t, db, "p", "P", seedUser(t, db, "ada", user.RoleAdmin)).ID
	repo := db.Projects()
	soon := time.Now().Add(time.Hour).UTC().Truncate(time.Millisecond)
	web := storage.HostLimit{"role=web"}

	var before, after *storage.MemberRights
	refusal := errors.New("refused")
	change := func(m storage.Membership, answer error) {
		t.Helper()
		m.ProjectID = project
		err := repo.ChangeMember(ctx, lee, m, adminPerm, func(was, now *storage.MemberRights) error {
			before, after = was, now
			return answer
		})
		if !errors.Is(err, answer) {
			t.Fatalf("%v, want %v", err, answer)
		}
	}

	change(storage.Membership{Role: user.RoleViewer}, refusal)
	if before != nil || after.Role.Slug != "viewer" || len(after.Role.Permissions) == 0 {
		t.Errorf("no member yet: %+v, %+v", before, after)
	}
	if members, err := repo.ListMembers(ctx, project); err != nil || len(members) != 0 {
		t.Errorf("a refused member: %+v, %v", members, err)
	}

	change(storage.Membership{Role: user.RoleViewer, EndsAt: soon, Hosts: web}, nil)
	change(storage.Membership{Role: user.RoleOperator, KeepHosts: true}, refusal)
	if before == nil || before.Role.Slug != "viewer" || !before.EndsAt.Equal(soon) || !before.Hosts.Within(web) || before.Hosts == nil {
		t.Errorf("as it was: %+v", before)
	}
	if after.Role.Slug != "operator" || !after.EndsAt.IsZero() || after.Hosts == nil || !after.Hosts.Within(web) {
		t.Errorf("as it would be, with the hosts kept: %+v", after)
	}

	if _, err := db.ExecContext(ctx, `UPDATE project_members SET ends_at = 1 WHERE user_id = ?`, lee); err != nil {
		t.Fatal(err)
	}
	change(storage.Membership{Role: user.RoleViewer, Hosts: web}, refusal)
	if before != nil {
		t.Errorf("after the end: %+v", before)
	}
}

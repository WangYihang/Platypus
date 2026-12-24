package operations

import (
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// Tunnels, on every replica, are checked as soon as a membership has ended, and
// not when none has.
func TestEndedMembersRecheckTunnels(t *testing.T) {
	f := newFixture(t)
	ts, asked := NewTunnels(f.db, nil, nil), 0
	ts.OnRecheck(func() { asked++ })
	s := New(Deps{DB: f.db, Tunnels: ts})
	viewer := f.callers[string(user.RoleViewer)]
	for _, c := range []struct {
		ends time.Duration
		want int
	}{{time.Hour, 0}, {-time.Second, 1}} {
		m := storage.Membership{ProjectID: "A", Role: user.RoleViewer, EndsAt: time.Now().Add(c.ends)}
		if err := f.db.Projects().SetMemberKeepAdmin(t.Context(), viewer.UserID, m, "projects:settings"); err != nil {
			t.Fatal(err)
		}
		if err := s.ClearEndedMembers(t.Context()); err != nil {
			t.Fatal(err)
		}
		if asked != c.want {
			t.Errorf("an end in %s: tunnels checked %d times, want %d", c.ends, asked, c.want)
		}
	}
}

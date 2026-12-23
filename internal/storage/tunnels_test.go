package storage_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// What a restart and the janitor forget: tunnels of replicas that are gone,
// never those of a live one, nor one that nobody connected yet.
func TestTunnels_Forget(t *testing.T) {
	now := time.Now().UTC()
	for name, c := range map[string]struct {
		forget func(db *storage.DB) (int64, error)
		stays  []string
	}{
		"a single server starts": {func(db *storage.DB) (int64, error) { return db.Tunnels().DeleteHeld(t.Context()) }, []string{"new"}},
		"replica a starts": {func(db *storage.DB) (int64, error) {
			db.ReplicaID = "a"
			return db.Tunnels().DeleteReclaimable(t.Context(), now.Add(-time.Minute))
		}, []string{"b", "new"}},
		"the janitor": {func(db *storage.DB) (int64, error) {
			return db.Tunnels().DeleteOfDeadReplicas(t.Context(), now.Add(-time.Minute))
		}, []string{"a", "b", "new"}},
	} {
		t.Run(name, func(t *testing.T) {
			db := newTestDB(t)
			ctx := t.Context()
			u := seedUser(t, db, "owner", user.RoleAdmin)
			p := seedProject(t, db, "p", "P", u)
			h := seedHost(t, db, p.ID, "m-1")
			for id, seen := range map[string]time.Time{"a": now, "b": now, "dead": now.Add(-time.Hour)} {
				if err := db.Replicas().Heartbeat(ctx, storage.Replica{ID: id, StartedAt: seen, HeartbeatAt: seen}); err != nil {
					t.Fatal(err)
				}
			}
			for i, id := range []string{"a", "b", "dead", "new"} {
				err := db.Tunnels().Create(ctx, &storage.Tunnel{
					ID: id, ProjectID: p.ID, HostID: h.ID, UserID: u.ID, Mode: "ports", CodeHash: "c",
					CodeExpiresAtMs: now.Add(time.Minute).UnixMilli(), CreatedAtMs: now.UnixMilli() + int64(i),
				})
				if err == nil && id != "new" {
					db.ReplicaID = id
					_, err = db.Tunnels().Connect(ctx, id, "c", now)
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			last, err := db.Tunnels().Get(ctx, "new")
			if err != nil {
				t.Fatal(err)
			}
			if n, err := db.Tunnels().Before(ctx, last, now); err != nil || n != (storage.TunnelCounts{User: 3, Host: 3, Server: 3}) {
				t.Errorf("before the last: %+v, %v", n, err)
			}
			if _, err := c.forget(db); err != nil {
				t.Fatal(err)
			}
			for _, id := range []string{"a", "b", "dead", "new"} {
				_, err := db.Tunnels().Get(ctx, id)
				want := slices.Contains(c.stays, id)
				if (err == nil) != want || (err != nil && !errors.Is(err, storage.ErrNotFound)) {
					t.Errorf("%s: %v, want it there: %v", id, err, want)
				}
			}
		})
	}
}

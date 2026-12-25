package storage_test

import (
	"context"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

func TestHosts_Summary(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	admin := seedUser(t, db, "admin", user.RoleAdmin)
	p := seedProject(t, db, "prod", "Prod", admin)
	now := time.Now().UTC()
	opts := storage.HostSummaryOpts{OnlineAfter: now.Add(-time.Minute), RecentAfter: now.Add(-7 * 24 * time.Hour), Names: 2}

	sum, err := db.Hosts().Summary(ctx, storage.AllHosts(), p.ID, opts)
	if err != nil || sum.Approved+sum.Pending != 0 || sum.PendingHosts == nil || sum.RecentlyOfflineHosts == nil {
		t.Fatalf("empty project = %+v %v", sum, err)
	}

	host := func(projectID, name, approval string, ago time.Duration) *storage.Host {
		t.Helper()
		h := seedHost(t, db, projectID, name)
		if _, err := db.ExecContext(ctx, `UPDATE hosts SET approval_status = ?, last_seen_at = ?, first_seen_at = ? WHERE id = ?`,
			approval, now.Add(-ago), now.Add(-ago), h.ID); err != nil {
			t.Fatal(err)
		}
		return h
	}
	host(p.ID, "up-1", "approved", 0)
	host(p.ID, "up-2", "approved", 30*time.Second)
	host(p.ID, "away-hour", "approved", time.Hour)
	host(p.ID, "away-day", "approved", 24*time.Hour)
	host(p.ID, "away-minutes", "approved", 5*time.Minute)
	host(p.ID, "gone", "approved", 30*24*time.Hour)
	host(p.ID, "waiting", "pending", time.Second)
	host(p.ID, "refused", "rejected", time.Second)
	host(seedProject(t, db, "other", "Other", admin).ID, "elsewhere", "approved", 0)
	if err := db.Hosts().Archive(ctx, host(p.ID, "archived", "approved", time.Hour).ID, admin.ID, "", now); err != nil {
		t.Fatal(err)
	}

	sum, err = db.Hosts().Summary(ctx, storage.AllHosts(), p.ID, opts)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Approved != 6 || sum.Online != 2 || sum.Offline != 4 || sum.RecentlyOffline != 3 || sum.Pending != 1 {
		t.Fatalf("counts = %+v", sum)
	}
	if l := sum.RecentlyOfflineHosts; len(l) != 2 || l[0].Hostname != "host-away-day" || l[1].Hostname != "host-away-hour" ||
		now.Sub(l[0].LastSeenAt).Round(time.Hour) != 24*time.Hour {
		t.Fatalf("recently offline = %+v", l)
	}
	if l := sum.PendingHosts; len(l) != 1 || l[0].Hostname != "host-waiting" {
		t.Fatalf("pending = %+v", l)
	}
}

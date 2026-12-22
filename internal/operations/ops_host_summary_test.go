package operations

import (
	"context"
	"testing"
	"time"
)

// A host that has been away for longer than the window is offline, but
// does not ask for attention.
func TestHostSummaryWindows(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	before, err := f.svc.HostSummary.Do(ctx, f.callers["viewer"], &ProjectRequest{Project: "A"})
	if err != nil {
		t.Fatal(err)
	}
	seen := func(id string, ago time.Duration) {
		t.Helper()
		if _, err := f.db.ExecContext(ctx, `UPDATE hosts SET last_seen_at = ? WHERE id = ?`, time.Now().Add(-ago).UTC(), id); err != nil {
			t.Fatal(err)
		}
	}
	seen(f.hostA.ID, 2*HostOnlineWindow)
	seen(f.dbA.ID, (HostRecentlyOfflineDays+1)*24*time.Hour)
	got, err := f.svc.HostSummary.Do(ctx, f.callers["viewer"], &ProjectRequest{Project: "A"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Approved != before.Approved || got.Online != before.Online-2 || got.Offline != before.Offline+2 ||
		got.RecentlyOffline != before.RecentlyOffline+1 || got.RecentlyOfflineDays != HostRecentlyOfflineDays {
		t.Fatalf("before %+v, after %+v", before, got)
	}
}

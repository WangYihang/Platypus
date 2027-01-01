package operations

import (
	"context"
	"testing"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/usage"
)

// The activity log has who switched sharing on or off, and nothing of an
// answer that changes nothing, as in the setup.
func TestUsageStatisticsAreRecorded(t *testing.T) {
	f := newFixture(t)
	ctx, admin := context.Background(), f.callers["global-admin"]
	svc := New(Deps{DB: f.db, Usage: usage.New(usage.Options{DB: f.db, Address: "https://usage.example.com"})})
	rec := activity.New(f.db)
	activity.SetRecorder(rec)
	t.Cleanup(func() { activity.SetRecorder(nil) })

	set := func(share bool) *usage.Statistics {
		t.Helper()
		st, err := svc.SetUsageStatistics.Do(ctx, admin, &SetUsageStatisticsRequest{Share: share})
		if err != nil || st.Sharing != share || st.Ask {
			t.Fatalf("%v: %+v, %v", share, st, err)
		}
		return st
	}
	count := func() (n int) {
		t.Helper()
		rec.Flush(ctx)
		rows, _, err := f.db.Activities().List(ctx, storage.AllHosts(), storage.ActivityFilter{Limit: 200})
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rows {
			if r.Action == "usage_statistics.set" {
				n++
			}
		}
		return n
	}
	for i, c := range []struct {
		share bool
		rows  int
	}{{false, 0}, {false, 0}, {true, 1}, {true, 1}, {false, 2}} {
		if st := set(c.share); st.Receiver != "usage.example.com" {
			t.Errorf("receiver %q", st.Receiver)
		}
		if n := count(); n != c.rows {
			t.Errorf("%d: %d rows, want %d", i, n, c.rows)
		}
	}
	if _, err := svc.SetUsageStatistics.Do(ctx, f.callers["admin"], &SetUsageStatisticsRequest{Share: true}); err == nil {
		t.Error("the administrator of a project answered for the server")
	}
	if _, err := svc.GetUsageStatistics.Do(ctx, f.callers["admin"], &SettingsRequest{}); err == nil {
		t.Error("the administrator of a project sees them")
	}
}

// Without a receiver or against the configuration nobody can switch it on.
func TestUsageStatisticsThatAreOff(t *testing.T) {
	f := newFixture(t)
	ctx, admin := context.Background(), f.callers["global-admin"]
	for name, o := range map[string]usage.Options{
		"a build without a receiver": {DB: f.db},
		"the configuration":          {DB: f.db, Address: "https://usage.example.com", OffBy: usage.OffByDoNotTrack},
	} {
		svc := New(Deps{DB: f.db, Usage: usage.New(o)})
		if _, err := svc.SetUsageStatistics.Do(ctx, admin, &SetUsageStatisticsRequest{Share: true}); KindOf(err) != apierror.CodeNotConfigured {
			t.Errorf("%s: %v", name, err)
		}
		if st, err := svc.GetUsageStatistics.Do(ctx, admin, &SettingsRequest{}); err != nil || st.Ask || st.Sharing || st.Available != (o.Address != "") {
			t.Errorf("%s: %+v, %v", name, st, err)
		}
	}
}

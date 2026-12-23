package operations

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/usage"
)

// Answers and deletions are in the activity log, also a deletion that the
// receiver did not confirm; the caller is told that plainly.
func TestUsageStatisticsAreRecorded(t *testing.T) {
	f := newFixture(t)
	ctx, admin := context.Background(), f.callers["global-admin"]
	if _, err := storage.EnsureSystemUser(ctx, f.db); err != nil {
		t.Fatal(err)
	}
	status := http.StatusInternalServerError
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }))
	defer receiver.Close()
	svc := New(Deps{DB: f.db, Usage: usage.New(usage.Options{DB: f.db, Address: receiver.URL, Mesh: func() bool { return false }})})
	rec := activity.New(f.db)
	activity.SetRecorder(rec)
	t.Cleanup(func() { activity.SetRecorder(nil) })

	on, err := svc.SetUsageStatistics.Do(ctx, admin, &SetUsageStatisticsRequest{Share: true})
	if err != nil || !on.Sharing || on.ID == "" {
		t.Fatalf("%+v, %v", on, err)
	}
	if _, err := svc.DeleteUsageStatistics.Do(ctx, admin, &SettingsRequest{}); KindOf(err) != apierror.CodeUpstream {
		t.Fatalf("a receiver that fails: %v", err)
	}
	status = http.StatusNoContent
	if st, err := svc.DeleteUsageStatistics.Do(ctx, admin, &SettingsRequest{}); err != nil || st.ID == on.ID {
		t.Fatalf("%+v, %v", st, err)
	}
	if _, err := svc.SetUsageStatistics.Do(ctx, f.callers["admin"], &SetUsageStatisticsRequest{Share: true}); err == nil {
		t.Error("the administrator of a project answered for the server")
	}

	rec.Close()
	rows, _, err := f.db.Activities().List(ctx, storage.ActivityFilter{Limit: 200})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range rows {
		got = append(got, r.Action+" "+r.Outcome)
	}
	for _, want := range []string{"usage_statistics.set success", "usage_statistics.delete error", "usage_statistics.delete success"} {
		if !slices.Contains(got, want) {
			t.Errorf("no %q in %v", want, got)
		}
	}
}

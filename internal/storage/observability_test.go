package storage_test

import (
	"context"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

func TestSchemaVersionMatchesExpected(t *testing.T) {
	db := newTestDB(t)
	want, err := storage.ExpectedSchemaVersion()
	if err != nil || want == 0 {
		t.Fatalf("ExpectedSchemaVersion = %d, %v", want, err)
	}
	got, err := db.SchemaVersion(context.Background())
	if err != nil || got != want {
		t.Fatalf("SchemaVersion = %d, %v; want %d", got, err, want)
	}
}

func TestObservabilityGroupCounts(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	admin := seedUser(t, db, "admin", user.RoleAdmin)
	proj := seedProject(t, db, "prod", "Production", admin)
	for i, osName := range []string{"linux", "linux", ""} {
		if _, err := db.Hosts().Upsert(ctx, &storage.HostIdentity{
			ProjectID: proj.ID, MachineID: string(rune('a' + i)), Fingerprint: string(rune('a' + i)),
			Hostname: "h", OS: osName, SeenAt: time.Now().UTC(),
		}); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := db.EnrolledAgentsByOSVersion(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int64{}
	for _, r := range rows {
		got[r.Labels[0]+"/"+r.Labels[1]] = r.Count
	}
	if got["linux/unknown"] != 2 || got["unknown/unknown"] != 1 {
		t.Errorf("enrolled = %v; want linux/unknown=2 unknown/unknown=1", got)
	}

	jobs, err := db.ResumableJobsByState(ctx)
	if err != nil || len(jobs) != 0 {
		t.Errorf("ResumableJobsByState on empty store = %v, %v", jobs, err)
	}
}

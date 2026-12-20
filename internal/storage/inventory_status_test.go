package storage_test

import (
	"context"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

func TestInventoryStatus_RecordSequence(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	admin := seedUser(t, db, "admin", user.RoleAdmin)
	proj := seedProject(t, db, "prod", "Production", admin)
	host := seedHostForInventoryTest(t, db, proj, "alpha")
	repo := db.InventoryStatuses()

	got, err := repo.ListByHost(ctx, host.ID)
	if err != nil || len(got) != 0 {
		t.Fatalf("empty: %v %v", got, err)
	}
	steps := []struct {
		at      int64
		errMsg  string
		success int64
		fails   int
	}{
		{100, "", 100, 0},
		{200, "boom", 100, 1},
		{300, "boom again", 100, 2},
		{400, "", 400, 0},
	}
	for _, st := range steps {
		if err := repo.Record(ctx, host.ID, proj.ID, storage.InventoryKindEnv, storage.InventoryTriggerSchedule, st.at, st.errMsg); err != nil {
			t.Fatal(err)
		}
		got, _ := repo.ListByHost(ctx, host.ID)
		s := got[storage.InventoryKindEnv]
		if s == nil || s.LastAttemptUnix != st.at || s.LastSuccessUnix != st.success ||
			s.ConsecutiveFailures != st.fails || s.LastError != st.errMsg || s.LastTrigger != "schedule" {
			t.Fatalf("after %+v: %+v", st, s)
		}
	}
	// A failure first, kinds are independent, long errors are cut.
	long := strings.Repeat("é", 400)
	if err := repo.Record(ctx, host.ID, proj.ID, storage.InventoryKindHistory, storage.InventoryTriggerConnect, 50, long); err != nil {
		t.Fatal(err)
	}
	got, _ = repo.ListByHost(ctx, host.ID)
	h := got[storage.InventoryKindHistory]
	if len(got) != 2 || h.LastSuccessUnix != 0 || h.ConsecutiveFailures != 1 || len(h.LastError) > 512 {
		t.Fatalf("history status: %+v", h)
	}
	// Rows go with the host.
	if _, err := db.ExecContext(ctx, `DELETE FROM hosts WHERE id = ?`, host.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := repo.ListByHost(ctx, host.ID); len(got) != 0 {
		t.Fatalf("status rows survived host delete: %v", got)
	}
}

func TestInventoryPolicy_CollectSwitches(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	admin := seedUser(t, db, "admin", user.RoleAdmin)
	proj := seedProject(t, db, "prod", "Production", admin)

	var none *storage.InventoryPolicy
	if !none.AutoCollects(storage.InventoryKindEnv) || !none.AutoCollects(storage.InventoryKindHistory) {
		t.Fatal("default policy must collect")
	}
	if err := db.InventoryPolicies().Put(ctx, &storage.InventoryPolicy{
		ProjectID: proj.ID, Mode: storage.InventoryModeFull, UpdatedAtUnix: 1, SkipHistory: true,
	}); err != nil {
		t.Fatal(err)
	}
	p, err := db.InventoryPolicies().Get(ctx, proj.ID, "")
	if err != nil || p.SkipEnv || !p.SkipHistory {
		t.Fatalf("round trip: %+v %v", p, err)
	}
	if !p.AutoCollects(storage.InventoryKindEnv) || p.AutoCollects(storage.InventoryKindHistory) {
		t.Fatal("AutoCollects ignores the switches")
	}
	p.Mode = storage.InventoryModeDisabled
	if p.AutoCollects(storage.InventoryKindEnv) {
		t.Fatal("disabled mode still collects")
	}
}

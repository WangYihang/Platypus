package storage_test

import (
	"slices"
	"testing"

	"github.com/WangYihang/Platypus/internal/storage"
)

func TestCollectorAndLimited(t *testing.T) {
	db := newTestDB(t)
	ctx := t.Context()
	project, host := seedSessionDeps(t, db)
	p, h := project.ID, host.ID
	repo := db.InventoryStatuses()
	for i, step := range []struct {
		version, failed string
		want            string
		at              int64
	}{{"1.0.0", "", "1.0.0", 1}, {"2.0.0", "no answer", "1.0.0", 1}, {"2.0.0", "", "2.0.0", 3}, {"", "", "", 4}} {
		err := repo.RecordFrom(ctx, h, p, storage.InventoryKindEnv, storage.InventoryTriggerManual, int64(i+1), step.failed, nil, step.version)
		if err != nil {
			t.Fatal(err)
		}
		if version, at, err := repo.Collector(ctx, h, storage.InventoryKindEnv); err != nil || version != step.want || at != step.at {
			t.Errorf("%d: %q at %d, %v", i, version, at, err)
		}
	}
	for tag, want := range map[string][]string{"1:x::h": nil, "1:x::h" + storage.ItemsFull: {storage.InventoryKindEnv}} {
		if _, err := db.ExecContext(ctx, `UPDATE alert_sources SET items_tag = ? WHERE host_id = ?`, tag, h); err != nil {
			t.Fatal(err)
		}
		if got, err := db.InventoryChanges().Limited(ctx, h); err != nil || !slices.Equal(got, want) {
			t.Errorf("%s: %v, %v", tag, got, err)
		}
	}
}

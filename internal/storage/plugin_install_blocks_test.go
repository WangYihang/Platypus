package storage_test

import (
	"context"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

func TestPluginInstallBlocks_DeleteMany(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	repo := db.PluginInstallBlocks()
	const agentID = "agent-x"
	now := time.Now()
	for _, id := range []string{"a", "b", "c"} {
		if _, err := repo.Record(ctx, storage.PluginInstallBlock{
			AgentID: agentID, PluginID: id, Version: "1", Reason: "r", Source: storage.BlockSourceReconcile,
		}, now); err != nil {
			t.Fatalf("record %s: %v", id, err)
		}
	}

	// Empty list is a no-op.
	if n, err := repo.DeleteMany(ctx, agentID, nil); err != nil || n != 0 {
		t.Fatalf("DeleteMany(nil) = %d, %v; want 0, nil", n, err)
	}

	// Deletes exactly the named existing rows in one statement; an
	// unknown id is silently ignored.
	n, err := repo.DeleteMany(ctx, agentID, []string{"a", "c", "missing"})
	if err != nil {
		t.Fatalf("DeleteMany: %v", err)
	}
	if n != 2 {
		t.Fatalf("DeleteMany removed %d; want 2", n)
	}
	left, err := repo.ListByAgent(ctx, agentID)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(left) != 1 || left[0].PluginID != "b" {
		t.Fatalf("remaining = %+v; want only b", left)
	}
}

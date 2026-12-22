package storage_test

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
)

func TestHostLists(t *testing.T) {
	db := storagetest.OpenDB(t)
	ctx := context.Background()
	h := storagetest.SeedFleet(t, db, 1, 1).Hosts[0][0]
	host, pid := h.ID, h.ProjectID
	for _, kind := range []string{storage.HostListPackages, storage.HostListServices, storage.HostListListeners} {
		if _, err := db.HostLists().Get(ctx, kind, host); !errors.Is(err, storage.ErrNotFound) {
			t.Fatalf("%s before the first read: %v", kind, err)
		}
		for at, payload := range []string{`{"items":[]}`, `{"items":["` + strings.Repeat(kind, 200) + `"]}`} {
			if err := db.HostLists().Save(ctx, kind, &storage.HostSnapshot{
				HostID: host, ProjectID: pid, CollectedAtUnix: int64(at), Payload: []byte(payload), ContentHash: payload,
			}); err != nil {
				t.Fatal(err)
			}
			got, err := db.HostLists().Get(ctx, kind, host)
			if err != nil || string(got.Payload) != payload || got.CollectedAtUnix != int64(at) {
				t.Fatalf("%s: %+v, %v", kind, got, err)
			}
		}
	}
	if err := db.HostLists().Save(ctx, "x", &storage.HostSnapshot{}); err == nil {
		t.Error("saved a list of an unknown kind")
	}
	if _, err := db.HostLists().Get(ctx, "x", host); err == nil || errors.Is(err, storage.ErrNotFound) {
		t.Errorf("unknown kind: %v", err)
	}
	// The lists go with the host.
	if _, err := db.ExecContext(ctx, `DELETE FROM hosts WHERE id = ?`, host); err != nil {
		t.Fatal(err)
	}
	if _, err := db.HostLists().Get(ctx, storage.HostListPackages, host); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("after the host was deleted: %v", err)
	}
}

func TestInventoryTimes(t *testing.T) {
	db := storagetest.OpenDB(t)
	ctx := context.Background()
	hosts := storagetest.SeedFleet(t, db, 1, 2).Hosts[0]
	h := hosts[0]
	if times, err := db.InventoryTimes(ctx, h.ID); err != nil || len(times) != 0 {
		t.Fatalf("nothing collected: %v, %v", times, err)
	}
	snap := func(at int64) *storage.HostSnapshot {
		return &storage.HostSnapshot{HostID: h.ID, ProjectID: h.ProjectID, CollectedAtUnix: at, UpdatedAtUnix: at, ContentHash: "h", Payload: []byte(`{}`)}
	}
	none := func(storage.SharedKeys) []*storage.AuditFinding { return nil }
	stamped := int64(500)
	_, historyErr := db.CommandHistory().UpsertEntries(ctx, h.ID, h.ProjectID, []*storage.CommandHistoryEntry{
		{Username: "root", Shell: "bash", SourcePath: "/r", EntryIndex: 1, OccurredAtUnix: stamped, Command: "a"},
		{Username: "root", Shell: "bash", SourcePath: "/r", EntryIndex: 2, Command: "b"},
		{Username: "amy", Shell: "zsh", SourcePath: "/a", EntryIndex: 1, Command: "c"},
	}, 14)
	for _, err := range []error{
		db.EnvSnapshots().Save(ctx, snap(11)), db.SSHAudits().Save(ctx, snap(12), nil, none), db.Autostart().Save(ctx, snap(13), nil, nil),
		historyErr, db.AuthEvents().SaveSource(ctx, h.ID, h.ProjectID, &storage.AuthSourceState{Source: "log", ReadAtUnix: 15}),
		db.HostLists().Save(ctx, storage.HostListPackages, snap(16)),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	times, err := db.InventoryTimes(ctx, h.ID)
	want := map[string]int64{
		storage.InventoryKindEnv: 11, storage.InventoryKindSSHAudit: 12, storage.InventoryKindAutostart: 13,
		storage.InventoryKindHistory: 14, storage.InventoryKindAuthEvents: 15, storage.HostListPackages: 16,
	}
	if err != nil || !maps.Equal(times, want) {
		t.Errorf("times %v, %v, want %v", times, err, want)
	}
	if times, _ := db.InventoryTimes(ctx, hosts[1].ID); len(times) != 0 {
		t.Errorf("another host: %v", times)
	}

	use, err := db.CommandHistory().Use(ctx, h.ID)
	if err != nil || !slices.Equal(use, []storage.CommandHistoryUse{
		{Username: "root", Shell: "bash", Commands: 2, LastUnix: stamped}, {Username: "amy", Shell: "zsh", Commands: 1},
	}) {
		t.Errorf("history use: %v, %v", use, err)
	}
}

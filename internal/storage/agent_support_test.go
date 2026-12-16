package storage_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

func TestHosts_AgentSupportRoundTrip(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	proj := seedProject(t, db, "p1", "P1", seedUser(t, db, "admin", user.RoleAdmin))
	if _, err := db.Hosts().Upsert(ctx, &storage.HostIdentity{
		ProjectID: proj.ID, MachineID: "m", Fingerprint: "f", Hostname: "h", SeenAt: time.Now(), AgentID: "a1",
	}); err != nil {
		t.Fatal(err)
	}
	h, _ := db.Hosts().GetByAgentID(ctx, "a1")
	if h.AgentSupport != nil {
		t.Fatal("fresh host must be legacy (NULL)")
	}
	adv := &plugincompat.Advertisement{HostFunctions: []string{"host_log"}, Features: []string{"x"}}
	if err := db.Hosts().SetAgentSupport(ctx, "a1", adv); err != nil {
		t.Fatal(err)
	}
	// Upsert (every reconnect) must not wipe it.
	if _, err := db.Hosts().Upsert(ctx, &storage.HostIdentity{
		ProjectID: proj.ID, MachineID: "m", Fingerprint: "f", Hostname: "h", SeenAt: time.Now(), AgentID: "a1",
	}); err != nil {
		t.Fatal(err)
	}
	s, err := db.Hosts().AgentSupportByAgentID(ctx, "a1")
	if err != nil || s.Legacy || !s.HostFunctions["host_log"] || !s.HasFeature("x") {
		t.Fatalf("support = %+v err %v", s, err)
	}
	if err := db.Hosts().SetAgentSupport(ctx, "a1", nil); err != nil {
		t.Fatal(err)
	}
	if s, _ := db.Hosts().AgentSupportByAgentID(ctx, "a1"); !s.Legacy {
		t.Fatal("nil must store legacy")
	}
	if err := db.Hosts().SetAgentSupport(ctx, "nope", adv); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("unknown agent err = %v", err)
	}
}

func TestPluginInstallBlocks_RecordReportsChangesOnly(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	repo := db.PluginInstallBlocks()
	b := storage.PluginInstallBlock{AgentID: "a", PluginID: "p", Version: "2", Reason: "r", Missing: []string{"x"}, Source: storage.BlockSourceReconcile}
	t0 := time.UnixMilli(1000)
	for i, want := range []bool{true, false, false} {
		changed, err := repo.Record(ctx, b, t0.Add(time.Duration(i)*time.Second))
		if err != nil || changed != want {
			t.Fatalf("record %d: changed = %v err %v; want %v", i, changed, err, want)
		}
	}
	b.Version = "3"
	if changed, _ := repo.Record(ctx, b, t0.Add(time.Hour)); !changed {
		t.Fatal("new version must count as a change")
	}
	list, _ := repo.ListByAgent(ctx, "a")
	if len(list) != 1 || list[0].Version != "3" || list[0].CreatedAt != t0.Add(time.Hour).UnixMilli() {
		t.Fatalf("list = %+v", list)
	}
	if ok, _ := repo.Clear(ctx, "a", "p"); !ok {
		t.Fatal("clear")
	}
	if list, _ := repo.ListByAgent(ctx, "a"); len(list) != 0 {
		t.Fatalf("after clear: %+v", list)
	}
}

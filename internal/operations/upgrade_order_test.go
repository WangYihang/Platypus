package operations

import (
	"io"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// The farthest hosts are upgraded first, and who carries others only after
// them, however many run at once. Two that name each other do not wait for ever.
func TestUpgradeOrder(t *testing.T) {
	for _, atOnce := range []int{1, 4} {
		f := newFixtureOn(t, storagetest.OpenDB(t))
		links := core.NewAgentLinkService()
		agents := []string{"g1", "g2", "m", "z", "x", "y"}
		for _, id := range agents {
			mkTestHost(t, f, "A", id, id)
		}
		if _, err := f.db.ExecContext(t.Context(), `UPDATE hosts SET approval_status = 'approved'`); err != nil {
			t.Fatal(err)
		}
		for id, next := range map[string]string{"z": "m", "m": "g1", "g1": "", "g2": "", "x": "y", "y": "x"} {
			if err := f.db.Relay().SetReported(t.Context(), id, storage.RelayReport{Next: next}, time.Now()); err != nil {
				t.Fatal(err)
			}
		}
		var mu sync.Mutex
		var began []string
		upgradeAgents(t, links, func(id string, stream io.ReadWriteCloser) {
			mu.Lock()
			began = append(began, id)
			mu.Unlock()
			sendProgress(stream, &v2pb.UpgradeProgress{Phase: v2pb.UpgradeProgress_PHASE_EXITING, ResolvedVersion: "2.0.0"})
		}, agents...)
		svc := newBulkServer(f.db, links, "s/1", "").svc
		started, err := svc.StartUpgradeBatch.Do(t.Context(), f.callers["admin"], &StartUpgradeBatchRequest{Project: "A", AgentIDs: agents, TargetVersion: "2.0.0", MaxConcurrency: atOnce})
		if err != nil {
			t.Fatal(err)
		}
		for id, h := range ended(t, f.db, started.ID) {
			if h.State != storage.BulkSucceeded {
				t.Errorf("%d at once: %s = %s %s", atOnce, id, h.State, h.Error)
			}
		}
		at := func(id string) int { return slices.Index(began, id) }
		if at("z") > at("m") || at("m") > at("g1") || len(began) != len(agents) {
			t.Errorf("%d at once: %v", atOnce, began)
		}
		if want := []string{"z", "m", "g1", "g2", "x", "y"}; atOnce == 1 && !slices.Equal(began, want) {
			t.Errorf("one at a time: %v, want %v", began, want)
		}
	}
}

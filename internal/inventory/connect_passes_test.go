package inventory

import (
	"context"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/storage"
)

// What a slow host's connect pass has not reached yet is not due.
func TestSchedulerLeavesOutHostsCollectedOnConnect(t *testing.T) {
	db, host := newInventoryTestDB(t)
	setAgent(t, db, host, "agent-a")
	addBackupCheck(t, db, &storage.BackupCheck{Path: "/backup/*"})
	s := &Scheduler{
		db: db, settings: fixedInterval(24 * time.Hour), logger: discardLogger(), lanes: lanes(), now: time.Now,
		connected: func() []string { return []string{"agent-a"} },
		collect:   func(context.Context, *storage.Host, string, string) error { return nil },
	}
	turns := 0
	CollectOnConnect(t.Context(), db, core.NewAgentLinkService(), fixedInterval(24*time.Hour), "agent-a", host.ProjectID, func(func()) bool {
		turns++
		if n := s.Sweep(context.Background()); n != 0 {
			t.Errorf("the scheduler ran %d collections during the connect pass", n)
		}
		return turns < 2 // the link ends
	})
	if n := s.Sweep(context.Background()); n != len(defaultKinds) {
		t.Errorf("ran %d after the pass; want all %d", n, len(defaultKinds))
	}
}

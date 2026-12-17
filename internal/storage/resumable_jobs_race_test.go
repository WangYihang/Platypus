package storage_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// Concurrent Creates for one (agent, plugin, method) leave exactly one
// active job: the partial unique index decides the race on both
// backends, and every loser sees ErrActiveJobExists rather than a raw
// constraint error. A file DB so the pool runs several connections.
func TestResumableJobs_CreateConcurrentOneActive(t *testing.T) {
	db := newTestDBFile(t)
	ctx := context.Background()
	u := seedUser(t, db, "alice", user.RoleAdmin)
	p := seedProject(t, db, "prod", "Prod", u)
	repo := db.ResumableJobs()

	const workers = 16
	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		won     int
		unknown []error
	)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			err := repo.Create(ctx, &storage.ResumableJob{
				ID: fmt.Sprintf("j%d", i), ProjectID: p.ID, HostID: "h1", AgentID: "a1", PluginID: "pl",
				Method: "scan", RequestJSON: "{}", State: storage.ResumableStateRunning,
				PauseMs: 5000, CreatedAt: 1, UpdatedAt: 1, NextRunAt: 1,
			})
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				won++
			case !errors.Is(err, storage.ErrActiveJobExists):
				unknown = append(unknown, err)
			}
		}(i)
	}
	wg.Wait()
	if len(unknown) > 0 {
		t.Fatalf("unexpected errors: %v", unknown)
	}
	if won != 1 {
		t.Fatalf("%d creates succeeded; want exactly 1", won)
	}
}

package operations

import (
	"cmp"
	"context"
	"slices"

	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
)

// upgradeOrder returns those of the queued agents that may be upgraded now, in
// groups, the farthest from the server first. A host that carries others of
// the task waits for them: it restarts with its new version, and they would
// lose the download.
func (u *AgentUpgrades) upgradeOrder(ctx context.Context, t *storage.BulkTask, queued []string) [][]string {
	ways, err := u.db.Relay().Ways(ctx, t.ProjectID)
	if err == nil && len(ways) == 0 {
		return [][]string{queued}
	}
	var open []*storage.BulkTaskHost
	if err == nil {
		open, err = u.db.BulkTasks().Hosts(ctx, storage.AllHosts(), t.ID, storage.BulkHostFilter{States: []string{storage.BulkQueued, storage.BulkRunning}})
	}
	if err != nil {
		log.L.WarnContext(ctx, "bulk_task.order_unknown", "task_id", t.ID, "error", err.Error())
		return [][]string{queued}
	}
	next := make(map[string]string, len(ways))
	for _, w := range ways {
		next[w.AgentID] = w.Next
	}
	needed, far := map[string]bool{}, map[string]int{}
	for _, h := range open {
		way := wayOf(h.AgentID, next)
		far[h.AgentID] = len(way)
		for _, id := range way {
			needed[id] = true
		}
	}
	ready := slices.DeleteFunc(slices.Clone(queued), func(id string) bool { return needed[id] })
	slices.SortStableFunc(ready, func(a, b string) int { return cmp.Compare(far[b], far[a]) })
	var groups [][]string
	for i, id := range ready {
		if i == 0 || far[id] != far[ready[i-1]] {
			groups = append(groups, nil)
		}
		groups[len(groups)-1] = append(groups[len(groups)-1], id)
	}
	return groups
}

// wayOf is who an agent goes through to the server; nobody if its way turns in
// a circle, as nobody then waits for ever.
func wayOf(id string, next map[string]string) []string {
	var way []string
	for at := next[id]; at != ""; at = next[at] {
		if at == id || slices.Contains(way, at) {
			return nil
		}
		way = append(way, at)
	}
	return way
}

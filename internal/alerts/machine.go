package alerts

import (
	"context"
	"time"

	"github.com/WangYihang/Platypus/internal/sentence"
	"github.com/WangYihang/Platypus/internal/storage"
)

// machineBaseline is when the host was last seen to run on another machine, in
// Unix seconds. Storage notes at most one such change a day.
type machineBaseline struct {
	SeenAt int64 `json:"seen_at"`
}

// machineChanged needs no first baseline: the source exists from the first
// change on.
func (e *Engine) machineChanged(ctx context.Context, in *input, base *machineBaseline, out *storage.AlertChanges) error {
	found, _, err := e.db.InventoryChanges().List(ctx, storage.AllHosts(), storage.InventoryChangeFilter{
		ProjectID: in.host.ProjectID, HostID: in.host.ID, Items: []string{storage.ChangeItemMachine},
		Since: base.SeenAt + 1, PageOpts: storage.PageOpts{Limit: 1},
	})
	if err != nil || len(found) == 0 {
		return err
	}
	c := found[0]
	base.SeenAt = c.SeenAt
	for _, r := range in.of(storage.AlertMachineChanged) {
		if time.Unix(c.SeenAt, 0).UnixMilli() >= r.ActiveFrom {
			out.Raise = append(out.Raise, in.raise(r, "", r.Severity, machineTitle(), machineSeen(c)))
		}
	}
	return nil
}

func machineTitle() sentence.Text {
	return sentence.Of("machine_changed", "Runs on a different machine")
}

// machineSeen has no hardware ID or serial number: not everybody who gets the
// alert may see them.
func machineSeen(c *storage.InventoryChange) sentence.Text {
	return sentence.Of("machine_when", "Its hardware changed between %s and %s.", "from", utc(time.Unix(c.AfterAt, 0)), "to", utc(time.Unix(c.SeenAt, 0)))
}

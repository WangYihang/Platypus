package alerts

import (
	"context"
	"errors"

	"github.com/WangYihang/Platypus/internal/changes"
	"github.com/WangYihang/Platypus/internal/storage"
)

// itemsOnly: there is no rule about source, but what changes in it is
// recorded.
func itemsOnly(source string) bool { return changes.Recorded(source) }

// itemChanges adds to out what changed in src since it was last evaluated
// (#453), and what is known of it now. Rules have no part in this.
func (e *Engine) itemChanges(ctx context.Context, src storage.AlertSource, out *storage.AlertChanges) error {
	if e.ItemKey == nil || !changes.Recorded(src.Source) {
		return nil
	}
	stamp, err := e.stamp(ctx, src)
	if errors.Is(err, storage.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	old, err := e.db.Alerts().ItemsTag(ctx, src)
	if err != nil {
		return err
	}
	if stamp.Same(e.ItemKey, old) {
		out.Items = &storage.SourceItems{Tag: old.Tag, At: stamp.At}
		return nil
	}
	if old.State, err = e.db.Alerts().ItemsState(ctx, src); err != nil {
		return err
	}
	now, err := changes.Read(ctx, e.db, e.ItemKey, src.Source, src.HostID)
	if err != nil {
		return err
	}
	// As in readKind, everything has to be of one collection.
	if again, err := e.stamp(ctx, src); err != nil || again != stamp {
		return errors.Join(err, errRewritten)
	}
	out.Items, out.Changed, err = changes.Compare(e.ItemKey, old, now, stamp)
	return err
}

// stamp says what the last collection of src was made of. It is stored
// before its status, which has the version of the collector: errRewritten
// in between.
func (e *Engine) stamp(ctx context.Context, src storage.AlertSource) (changes.Stamp, error) {
	hash, at, err := e.db.SnapshotStamp(ctx, src.Source, src.HostID)
	if err != nil {
		return changes.Stamp{}, err
	}
	collector, done, err := e.db.InventoryStatuses().Collector(ctx, src.HostID, src.Source)
	if err == nil && at > done {
		err = errRewritten
	}
	return changes.Stamp{Collector: collector, Hash: hash, At: at}, err
}

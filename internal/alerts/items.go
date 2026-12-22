package alerts

import (
	"context"
	"errors"

	"github.com/WangYihang/Platypus/internal/changes"
	"github.com/WangYihang/Platypus/internal/storage"
)

// itemChanges adds to out what changed in src since it was last evaluated
// (#453), and what is known of it now. Rules have no part in this.
func (e *Engine) itemChanges(ctx context.Context, src storage.AlertSource, out *storage.AlertChanges) error {
	if e.ItemKey == nil || !changes.Recorded(src.Source) {
		return nil
	}
	hash, at, err := e.db.SnapshotStamp(ctx, src.Source, src.HostID)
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
	next := &storage.SourceItems{Tag: e.ItemKey.Tag(hash), At: at}
	if next.Tag == old.Tag {
		out.Items = next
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
	if again, _, err := e.db.SnapshotStamp(ctx, src.Source, src.HostID); err != nil || again != hash {
		return errors.Join(err, errRewritten)
	}
	next.State, out.Changed, err = changes.Compare(e.ItemKey, old, now, next.Tag)
	out.Items = next
	return err
}

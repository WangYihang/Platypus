package operations

import (
	"context"

	"github.com/WangYihang/Platypus/internal/storage"
)

// HostListFeed is what the host list change feed (the /notify
// host_list and host_online events) reads. It has no caller: the
// server polls for every project, and the /notify hub delivers each
// event only to the users who may read its project.
type HostListFeed struct {
	db *storage.DB
}

// NewHostListFeed returns the feed over db.
func NewHostListFeed(db *storage.DB) *HostListFeed { return &HostListFeed{db: db} }

// Revisions returns every project's host list revision and the
// last_seen_at of its hosts.
func (f *HostListFeed) Revisions(ctx context.Context) (map[string]int64, []storage.HostSeen, error) {
	return f.db.Hosts().AllHostListRevisions(ctx)
}

// Host returns one host row.
func (f *HostListFeed) Host(ctx context.Context, id string) (*storage.Host, error) {
	return f.db.Hosts().GetByID(ctx, id)
}

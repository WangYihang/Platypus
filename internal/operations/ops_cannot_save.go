package operations

import (
	"context"
	"time"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/storage"
)

// CannotSave says that the server cannot store anything.
type CannotSave struct {
	Problem string    `json:"problem" enums:"disk_full,read_only,io_error"`
	Since   time.Time `json:"since"`
	// FreeBytes and TotalBytes are of the disk of the database, for who has
	// admin:settings; absent if the database is PostgreSQL.
	FreeBytes  *uint64 `json:"free_bytes,omitempty"`
	TotalBytes *uint64 `json:"total_bytes,omitempty"`
}

// CannotSaveOf returns nil while db can save. Everybody who is signed in may
// know, and so no failure to check the permission hides it. room is that of
// the disk of the database.
func CannotSaveOf(ctx context.Context, db *storage.DB, caller *Caller, room func() (free, total uint64, ok bool)) *CannotSave {
	now := db.Saving()
	if now.Problem == "" {
		return nil
	}
	out := &CannotSave{Problem: string(now.Problem), Since: now.Since.UTC()}
	if caller == nil {
		return out
	}
	if may, err := authz.New(db).Can(ctx, &caller.Principal, authz.AdminSettings, authz.Resource{Server: true}); err != nil || !may {
		return out
	}
	if free, total, ok := room(); ok {
		out.FreeBytes, out.TotalBytes = &free, &total
	}
	return out
}

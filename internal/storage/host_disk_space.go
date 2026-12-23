package storage

import (
	"context"
	"fmt"
	"strings"
)

// The last search for what uses the space of a file system (#582) is a row in
// host_audits. Its kind is this prefix and the mount point.
const diskSpaceKind = "disk_space:"

// DiskSpaceRepo stores the last search of each file system of a host.
type DiskSpaceRepo struct{ db *DB }

// DiskSpace returns the DiskSpaceRepo of db.
func (db *DB) DiskSpace() DiskSpaceRepo { return DiskSpaceRepo{db: db} }

func (r DiskSpaceRepo) store(mountpoint string) snapshotStore {
	store := auditStore(diskSpaceKind + mountpoint)
	store.db = r.db
	return store
}

// Save replaces the last search of the file system at mountpoint.
func (r DiskSpaceRepo) Save(ctx context.Context, mountpoint string, snap *HostSnapshot) error {
	return r.store(mountpoint).save(ctx, snap)
}

// Get returns the last search of the file system at mountpoint, or ErrNotFound.
func (r DiskSpaceRepo) Get(ctx context.Context, hostID, mountpoint string) (*HostSnapshot, error) {
	return r.store(mountpoint).get(ctx, hostID)
}

// List returns the last searches of a host, by mount point.
func (r DiskSpaceRepo) List(ctx context.Context, hostID string) (map[string]*HostSnapshot, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT kind, project_id, collected_at_unix, updated_at_unix, payload, payload_encoding
		FROM host_audits WHERE host_id = ? AND SUBSTR(kind, 1, ?) = ?`, hostID, len(diskSpaceKind), diskSpaceKind)
	if err != nil {
		return nil, fmt.Errorf("host_audits: disk space: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]*HostSnapshot{}
	for rows.Next() {
		var kind, payload, encoding string
		snap := &HostSnapshot{HostID: hostID}
		if err := rows.Scan(&kind, &snap.ProjectID, &snap.CollectedAtUnix, &snap.UpdatedAtUnix, &payload, &encoding); err != nil {
			return nil, fmt.Errorf("host_audits: disk space: %w", err)
		}
		snap.Payload = decodeSnapshotPayload(payload, encoding)
		out[strings.TrimPrefix(kind, diskSpaceKind)] = snap
	}
	return out, rows.Err()
}

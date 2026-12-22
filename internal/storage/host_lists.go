package storage

import (
	"context"
	"fmt"
)

// Lists of a host that are read from its agent on request and kept for
// comparing hosts (#473).
const (
	HostListPackages  = "packages"
	HostListServices  = "services"
	HostListListeners = "listeners"
)

var hostListTables = map[string]string{
	HostListPackages:  "host_package_lists",
	HostListServices:  "host_service_lists",
	HostListListeners: "host_listener_lists",
}

// HostListRepo stores the list last read from each host, by kind.
type HostListRepo struct {
	db *DB
}

func (db *DB) HostLists() *HostListRepo { return &HostListRepo{db: db} }

func (r *HostListRepo) store(kind string) (snapshotStore, error) {
	table := hostListTables[kind]
	if table == "" {
		return snapshotStore{}, fmt.Errorf("unknown host list %q", kind)
	}
	return snapshotStore{db: r.db.DB, table: table}, nil
}

// Save replaces the host's list; see snapshotStore.save.
func (r *HostListRepo) Save(ctx context.Context, kind string, list *HostSnapshot) error {
	s, err := r.store(kind)
	if err != nil {
		return err
	}
	return s.save(ctx, list)
}

// Get returns the list last read from the host, or ErrNotFound when it
// never was.
func (r *HostListRepo) Get(ctx context.Context, kind, hostID string) (*HostSnapshot, error) {
	s, err := r.store(kind)
	if err != nil {
		return nil, err
	}
	return s.get(ctx, hostID)
}

package storage_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
)

func TestHostLists(t *testing.T) {
	db := storagetest.OpenDB(t)
	ctx := context.Background()
	h := storagetest.SeedFleet(t, db, 1, 1).Hosts[0][0]
	host, pid := h.ID, h.ProjectID
	for _, kind := range []string{storage.HostListPackages, storage.HostListServices, storage.HostListListeners} {
		if _, err := db.HostLists().Get(ctx, kind, host); !errors.Is(err, storage.ErrNotFound) {
			t.Fatalf("%s before the first read: %v", kind, err)
		}
		for at, payload := range []string{`{"items":[]}`, `{"items":["` + strings.Repeat(kind, 200) + `"]}`} {
			if err := db.HostLists().Save(ctx, kind, &storage.HostSnapshot{
				HostID: host, ProjectID: pid, CollectedAtUnix: int64(at), Payload: []byte(payload), ContentHash: payload,
			}); err != nil {
				t.Fatal(err)
			}
			got, err := db.HostLists().Get(ctx, kind, host)
			if err != nil || string(got.Payload) != payload || got.CollectedAtUnix != int64(at) {
				t.Fatalf("%s: %+v, %v", kind, got, err)
			}
		}
	}
	if err := db.HostLists().Save(ctx, "x", &storage.HostSnapshot{}); err == nil {
		t.Error("saved a list of an unknown kind")
	}
	if _, err := db.HostLists().Get(ctx, "x", host); err == nil || errors.Is(err, storage.ErrNotFound) {
		t.Errorf("unknown kind: %v", err)
	}
	// The lists go with the host.
	if _, err := db.ExecContext(ctx, `DELETE FROM hosts WHERE id = ?`, host); err != nil {
		t.Fatal(err)
	}
	if _, err := db.HostLists().Get(ctx, storage.HostListPackages, host); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("after the host was deleted: %v", err)
	}
}

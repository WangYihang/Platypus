package storage_test

import (
	"context"
	"errors"
	"testing"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
)

func TestDiskSpace(t *testing.T) {
	db := storagetest.OpenDB(t)
	ctx := context.Background()
	hosts := storagetest.SeedFleet(t, db, 1, 2).Hosts[0]
	h, repo := hosts[0], db.DiskSpace()
	save := func(mountpoint, payload string) {
		t.Helper()
		if err := repo.Save(ctx, mountpoint, &storage.HostSnapshot{HostID: h.ID, ProjectID: h.ProjectID, CollectedAtUnix: 5, UpdatedAtUnix: 6, Payload: []byte(payload)}); err != nil {
			t.Fatal(err)
		}
	}
	save("/", `{"n":1}`)
	save("/srv/a b", `{"n":2}`)
	save("/", `{"n":3}`)
	// The audits of the host are something else.
	if err := db.HostAudits(storage.InventoryKindHardware).Save(ctx, &storage.HostSnapshot{HostID: h.ID, ProjectID: h.ProjectID, Payload: []byte(`{}`)}, nil, nil); err != nil {
		t.Fatal(err)
	}
	if got, err := repo.Get(ctx, h.ID, "/"); err != nil || string(got.Payload) != `{"n":3}` || got.CollectedAtUnix != 5 {
		t.Errorf("/ = %+v, %v", got, err)
	}
	if _, err := repo.Get(ctx, h.ID, "/srv"); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("/srv: %v", err)
	}
	if list, err := repo.List(ctx, h.ID); err != nil || len(list) != 2 || string(list["/srv/a b"].Payload) != `{"n":2}` {
		t.Errorf("list = %v, %v", list, err)
	}
	if list, err := repo.List(ctx, hosts[1].ID); err != nil || len(list) != 0 {
		t.Errorf("the other host has %v, %v", list, err)
	}
}

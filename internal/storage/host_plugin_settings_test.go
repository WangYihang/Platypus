package storage_test

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

func TestHostPluginSettings(t *testing.T) {
	db := newTestDB(t)
	ctx := t.Context()
	admin := seedUser(t, db, "admin", user.RoleAdmin)
	here, there := seedProject(t, db, "p1", "Project 1", admin), seedProject(t, db, "p2", "Project 2", admin)
	h, other := seedHost(t, db, here.ID, "m1"), seedHost(t, db, there.ID, "m2")
	repo := db.HostPluginSettings()

	if got, err := repo.Get(ctx, h.ID, "p"); got != nil || err != nil {
		t.Fatalf("Get without settings = %+v, %v", got, err)
	}
	row := &storage.HostPluginSettings{
		HostID: h.ID, PluginID: "p", Settings: json.RawMessage(`{"password":{"$secret":"sec_1"}}`), SchemaVersion: 2,
		MayDo:     storage.PluginMayDo{PublisherKeyID: "k", Granted: []string{"net.http"}, Scopes: []pluginbundle.CapabilityScope{{Family: "net.http", Hosts: []string{"a"}}}},
		UpdatedBy: admin.ID, UpdatedAt: time.UnixMilli(5).UTC(),
	}
	plain := &storage.HostPluginSettings{HostID: h.ID, PluginID: "q", Settings: json.RawMessage(`{}`), UpdatedBy: admin.ID, UpdatedAt: time.UnixMilli(1).UTC()}
	elsewhere := *row
	elsewhere.HostID = other.ID
	for _, r := range []*storage.HostPluginSettings{plain, row, &elsewhere} {
		if err := repo.Save(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	row.SchemaVersion, row.UpdatedAt = 3, time.UnixMilli(9).UTC()
	if err := repo.Save(ctx, row); err != nil {
		t.Fatal(err)
	}
	if got, err := repo.Get(ctx, h.ID, "p"); err != nil || !reflect.DeepEqual(got, row) {
		t.Errorf("Get = %+v, %v; want %+v", got, err, row)
	}
	if got, err := repo.OfHost(ctx, h.ID); err != nil || len(got) != 2 || got[0].PluginID != "p" || got[1].PluginID != "q" {
		t.Errorf("OfHost = %+v, %v", got, err)
	}
	if got, err := repo.WithSecrets(ctx, here.ID); err != nil || len(got) != 1 || !reflect.DeepEqual(got[0], row) {
		t.Errorf("WithSecrets = %+v, %v", got, err)
	}
	if err := repo.Delete(ctx, h.ID, "p"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM hosts WHERE id = ?`, other.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := repo.WithSecrets(ctx, there.ID); err != nil || len(got) != 0 {
		t.Errorf("a removed host has settings: %+v, %v", got, err)
	}
	if got, err := repo.OfHost(ctx, h.ID); err != nil || len(got) != 1 {
		t.Errorf("OfHost after Delete = %+v, %v", got, err)
	}
}

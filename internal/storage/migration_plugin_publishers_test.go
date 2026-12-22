package storage

import (
	"context"
	"errors"
	"testing"
)

// pluginPublishersMigration is the version of the migration that adds
// plugin_publishers and seeds plugins.allow_unknown_publishers (#475).
const pluginPublishersMigration = "000068"

func allowUnknownSeed(t *testing.T, seed func(*DB)) (*AdminSetting, error) {
	t.Helper()
	return settingAfterMigration(t, pluginPublishersMigration, "plugins.allow_unknown_publishers", seed)
}

// settingAfterMigration opens a database at the release before the
// migration, lets seed fill it, migrates it and returns the row of the
// setting, if any.
func settingAfterMigration(t *testing.T, migration, key string, seed func(*DB)) (*AdminSetting, error) {
	t.Helper()
	url := rollingURL(t)
	old, err := openURLWith(url, migrationsBefore(t, migration))
	if err != nil {
		t.Fatalf("open pre-migration database: %v", err)
	}
	seed(old)
	must(t, old.Close())
	db, err := openURLWith(url, migrationsFS)
	if err != nil {
		t.Fatalf("open migrated database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db.AdminSettings().Get(context.Background(), key)
}

// A fresh database gets no row: the setting's default, false, refuses
// unknown publishers.
func TestMigrationPluginPublishers_FreshRefusesUnknown(t *testing.T) {
	if _, err := allowUnknownSeed(t, func(*DB) {}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("fresh database: want no setting row, got %v", err)
	}
}

// A database with a project already (an upgraded deployment) keeps
// allowing them: the row is seeded true and attributed to a user.
func TestMigrationPluginPublishers_UpgradedKeepsAllowing(t *testing.T) {
	var uid string
	row, err := allowUnknownSeed(t, func(db *DB) {
		p, err := db.Projects().GetByID(context.Background(), seedProjectForCluster(t, db))
		must(t, err)
		uid = p.CreatedBy
	})
	if err != nil {
		t.Fatalf("upgraded database: %v", err)
	}
	if row.Value != "true" || row.UpdatedBy != uid {
		t.Fatalf("seeded row = %+v, want true by %s", row, uid)
	}
}

// Users alone (a server that never got past setup) are not data.
func TestMigrationPluginPublishers_UsersOnlyIsFresh(t *testing.T) {
	_, err := allowUnknownSeed(t, func(db *DB) {
		_, err := EnsureSystemUser(context.Background(), db)
		must(t, err)
	})
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("users only: want no setting row, got %v", err)
	}
}

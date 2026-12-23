package storage

import (
	"context"
	"errors"
	"testing"
)

// meshEnabledMigration is the version of the migration that keeps the mesh
// on where it ran before it had a setting (#569).
const meshEnabledMigration = "000085"

func meshAfterMigration(t *testing.T, seed func(*DB)) (*AdminSetting, error) {
	t.Helper()
	return settingAfterMigration(t, meshEnabledMigration, "mesh.enabled", seed)
}

// A new deployment gets no row, so the default applies: off. That a user
// exists already does not make it an old one.
func TestMigrationMeshEnabled_NewIsOff(t *testing.T) {
	for name, seed := range map[string]func(*DB){
		"empty": func(*DB) {},
		"a user": func(db *DB) {
			_, err := EnsureSystemUser(context.Background(), db)
			must(t, err)
		},
	} {
		if row, err := meshAfterMigration(t, seed); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: row = %+v, %v; want none", name, row, err)
		}
	}
}

func TestMigrationMeshEnabled_UpgradedStaysOn(t *testing.T) {
	row, err := meshAfterMigration(t, func(db *DB) { seedProjectForCluster(t, db) })
	must(t, err)
	if row.Value != "true" {
		t.Fatalf("mesh.enabled = %q, want true", row.Value)
	}
}

package storage

import (
	"context"
	"errors"
	"testing"
)

// passwordLengthMigration is the first one after v2.13.0, which has 000166.
const passwordLengthMigration = "000167"

func passwordLengthSeed(t *testing.T, seed func(*DB)) (*AdminSetting, error) {
	t.Helper()
	return settingAfterMigration(t, passwordLengthMigration, "auth.min_password_length", seed)
}

// A new server, and one that never got past the setup, have the default.
func TestMigrationPasswordLength_New(t *testing.T) {
	for name, seed := range map[string]func(*DB){
		"empty": func(*DB) {},
		"users": func(db *DB) { oldSystemUser(t, db) },
	} {
		if row, err := passwordLengthSeed(t, seed); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: want no setting row, got %+v, %v", name, row, err)
		}
	}
}

// A server of v2.13.0 goes on taking 8 characters, and none of its other
// settings changes.
func TestMigrationPasswordLength_OfV2130(t *testing.T) {
	var uid string
	var before []*AdminSetting
	url := rollingURL(t)
	old, err := openURLWith(url, migrationsBefore(t, passwordLengthMigration))
	if err != nil {
		t.Fatal(err)
	}
	p, err := old.Projects().GetByID(context.Background(), seedProjectForCluster(t, old))
	must(t, err)
	uid = p.CreatedBy
	before, err = old.AdminSettings().All(context.Background())
	must(t, err)
	must(t, old.Close())
	db, err := openURLWith(url, migrationsFS)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	row, err := db.AdminSettings().Get(context.Background(), "auth.min_password_length")
	if err != nil || row.Value != "8" || row.UpdatedBy != uid {
		t.Fatalf("setting = %+v, %v; want 8 by %s", row, err, uid)
	}
	after, err := db.AdminSettings().All(context.Background())
	if err != nil || len(after) != len(before)+1 {
		t.Errorf("settings before %+v, after %+v, %v", before, after, err)
	}
}

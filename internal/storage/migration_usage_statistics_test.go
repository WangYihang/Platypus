package storage

import (
	"context"
	"testing"
	"time"
)

// A server of v2.13.0 comes through the upgrade without an answer, so it asks
// and sends nothing (#578).
func TestUsageStatisticsAfterAnUpgradeFromV2130(t *testing.T) {
	ctx, url := context.Background(), rollingURL(t)
	old, err := openURLWith(url, migrationsBefore(t, passwordLengthMigration))
	if err != nil {
		t.Fatal(err)
	}
	seedProjectForCluster(t, old)
	must(t, old.Close())
	db, err := openURLWith(url, migrationsFS)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	rows, err := db.QueryContext(ctx, `SELECT key FROM server_state WHERE key LIKE 'usage%' UNION SELECT key FROM admin_settings WHERE key LIKE 'usage%'`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	if rows.Next() {
		t.Error("the upgrade left something about the usage statistics")
	}
	if f, err := db.UsageFacts(ctx, time.Now().Add(-time.Hour)); err != nil || f.Hosts != 0 || f.Alerts {
		t.Errorf("%+v, %v", f, err)
	}
}

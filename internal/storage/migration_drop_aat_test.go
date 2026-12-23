package storage

import "testing"

// The index of the removed AI agent tokens is gone after the migrations.
func TestMigration_DropAAT_IndexGone(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	var name string
	err = db.QueryRow(
		`SELECT name FROM sqlite_master WHERE type='index' AND name='idx_auth_tokens_aat_active'`,
	).Scan(&name)
	if err == nil {
		t.Fatal("idx_auth_tokens_aat_active still present after migration 17; expected drop")
	}
}

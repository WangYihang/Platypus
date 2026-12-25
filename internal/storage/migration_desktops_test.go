package storage

import (
	"slices"
	"testing"
)

// desktops:open goes to no role but those that hold everything else that
// admin does. boss is one from before recordings:read-input.
func TestMigrationDesktops_Roles(t *testing.T) {
	db := upgradedFrom(t, "000129", slices.Concat(
		roleLike("boss", "admin", "recordings:read-input"), roleLike("almost-boss", "admin", "admin:roles"), roleLike("ops", "operator"))...)
	wantRolesWith(t, db, "desktops:open", map[string]bool{
		"admin": true, "operator": false, "viewer": false, "boss": true, "almost-boss": false, "ops": false,
	})
}

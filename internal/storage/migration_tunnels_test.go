package storage

import (
	"slices"
	"testing"
)

// tunnels:open goes to every role that holds all of admin's permissions, as
// each new one of admin does: some pages ask for all of them.
func TestMigrationTunnels_Roles(t *testing.T) {
	db := upgradedFrom(t, "000110", slices.Concat(
		roleLike("boss", "admin"), roleLike("almost-boss", "admin", "admin:roles"), roleLike("ops", "operator"))...)
	wantRolesWith(t, db, "tunnels:open", map[string]bool{
		"admin": true, "operator": true, "viewer": false, "boss": true, "almost-boss": false, "ops": false,
	})
}

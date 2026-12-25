package storage

import "testing"

// An upgrade gives recordings:read-input to the builtin role admin only.
func TestMigrationRecordingInput_Roles(t *testing.T) {
	db := upgradedFrom(t, "000126", roleLike("boss", "admin")...)
	wantRolesWith(t, db, "recordings:read-input", map[string]bool{"admin": true, "operator": false, "viewer": false, "boss": false})
}

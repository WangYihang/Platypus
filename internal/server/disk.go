package server

import (
	"fmt"
	"path/filepath"

	"github.com/WangYihang/Platypus/internal/diskfree"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/utils/config"
)

// databaseRoom is the room on the disk of the database, not ok if that is
// PostgreSQL.
func databaseRoom(cfg *config.Options) func() (free, total uint64, ok bool) {
	return func() (free, total uint64, ok bool) {
		dsn := cfg.DatabaseDSN()
		if !storage.IsSQLite(dsn) {
			return 0, 0, false
		}
		room, err := diskfree.Of(filepath.Dir(storage.SQLiteFile(dsn)))
		return room.Free, room.Total, err == nil
	}
}

// noRoomToStart is less than SQLite needs to open a database whose log it
// emptied before.
const noRoomToStart = 1 << 20

// explainOpen adds to the error of a database that does not open that its disk
// is full: SQLite only says "disk I/O error" then.
func explainOpen(cfg *config.Options, err error) error {
	free, _, ok := databaseRoom(cfg)()
	if !ok || free >= noRoomToStart || storage.SaveProblemOf(err) == "" {
		return err
	}
	return fmt.Errorf("the disk of the database is full (%d KB free): make room on it and start again, but never delete the database or its -wal file: %w", free>>10, err)
}

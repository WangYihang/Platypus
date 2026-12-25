package operations

import (
	"context"
	"errors"
	"testing"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/objstore"
	"github.com/WangYihang/Platypus/internal/storage/pgtest"
)

// On a full disk the file of a recording goes first, which makes room for the
// rest. Here there is none until later, and the recording can be deleted then.
func TestDeleteRecordingOnFullDisk(t *testing.T) {
	if pgtest.Enabled() {
		t.Skip("fills a SQLite database")
	}
	f := newSessionFixture(t)
	ctx := context.Background()
	f.db.LimitConnections(1)
	for _, q := range []string{
		`CREATE TABLE filler (x BLOB)`,
		`CREATE TRIGGER fill BEFORE DELETE ON terminal_recordings BEGIN INSERT INTO filler VALUES (zeroblob(1000000)); END`,
		`PRAGMA max_page_count = 1`, // the size it has
	} {
		if _, err := f.db.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	admin := f.callers["admin"]
	if err := f.call("delete_recording", admin, f.dbA); KindOf(err) != apierror.CodeCannotSave {
		t.Errorf("full: %v", err)
	}
	if _, err := f.store.Stat(ctx, "recordings/"+f.recs["A"]+".cast"); !errors.Is(err, objstore.ErrNotExist) {
		t.Errorf("the file is still there: %v", err)
	}
	if _, err := f.db.ExecContext(ctx, `DROP TRIGGER fill`); err != nil {
		t.Fatal(err)
	}
	if err := f.call("delete_recording", admin, f.dbA); err != nil {
		t.Errorf("with room: %v", err)
	}
}

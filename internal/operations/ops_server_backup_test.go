package operations

import (
	"context"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
)

func TestServerBackupOverdue(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	reg := settings.New(f.db, nil)
	f.svc.settings = reg
	installed, err := f.db.InstalledAt(ctx)
	if err != nil || installed.Unix() == 0 {
		t.Fatalf("installed at %v, %v", installed, err)
	}
	day := 24 * time.Hour
	overdue := func(at time.Time) bool {
		t.Helper()
		f.svc.now = func() time.Time { return at }
		b, err := f.svc.getServerBackup(ctx, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		return b.Overdue
	}
	if overdue(installed.Add(7*day)) || !overdue(installed.Add(7*day+time.Second)) {
		t.Error("without a backup, the age of the server counts")
	}
	last := installed.Add(30 * day)
	if err := f.db.SetState(ctx, storage.StateLastBackup, storage.LastBackup{At: last}); err != nil {
		t.Fatal(err)
	}
	if overdue(last.Add(7*day)) || !overdue(last.Add(7*day+time.Second)) {
		t.Error("with a backup, its age counts")
	}
	if err := reg.Set(ctx, settings.KeyBackupWarnDays, "0", "u-global-admin"); err != nil {
		t.Fatal(err)
	}
	if overdue(last.Add(1000 * day)) {
		t.Error("0 days still warns")
	}
}

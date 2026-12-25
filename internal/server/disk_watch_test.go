package server

import (
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/datadisk"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
)

// The channels are told once when a disk gets low and once when it is almost
// full, and again only after it had room.
func TestDiskWatch(t *testing.T) {
	db := storagetest.OpenDB(t)
	ch := &storage.AlertChannel{Name: "Ops", Kind: "json", Enabled: true, Language: "en-US", TimeZone: "UTC", Events: []string{storage.EventServerDiskLow}}
	if err := db.Alerts().CreateChannel(t.Context(), ch, storage.ChannelSettings{"url": "https://x.example"}, 20, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	const mb, total = 1 << 20, 40 << 30
	for i, step := range []struct {
		free uint64
		told int
	}{{30 << 30, 0}, {3 << 30, 1}, {2 << 30, 1}, {4200 * mb, 1}, {100 * mb, 2}, {90 * mb, 2}, {30 << 30, 2}, {3 << 30, 3}} {
		// A new one each time, as after a restart.
		w := &diskWatch{db: db, now: time.Now, disks: func() []datadisk.Disk {
			return []datadisk.Disk{{Path: "/data", Free: step.free, Total: total}}
		}}
		if err := w.check(t.Context()); err != nil {
			t.Fatal(err)
		}
		var n int
		if err := db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM event_notices WHERE event = ?`, storage.EventServerDiskLow).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != step.told {
			t.Errorf("step %d, %d MB free: told %d times, want %d", i, step.free/mb, n, step.told)
		}
	}
}

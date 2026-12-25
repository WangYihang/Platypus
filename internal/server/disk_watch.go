package server

import (
	"context"
	"maps"
	"path/filepath"
	"time"

	"github.com/WangYihang/Platypus/internal/datadisk"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/objstore"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/utils/config"
)

// ownDisks are the disks that this server writes to.
func ownDisks(cfg *config.Options) *datadisk.Disks {
	places := []datadisk.Place{{Holds: "data", Dir: cfg.DataDir}}
	parts := map[string]string{
		"spool/": "recordings", ".backup-": "backups",
		"plugin-marketplace/": "plugins", "system-plugins/": "plugins",
	}
	if dsn := cfg.DatabaseDSN(); storage.IsSQLite(dsn) {
		file := storage.SQLiteFile(dsn)
		places = append(places, datadisk.Place{Holds: "database", Dir: filepath.Dir(file)})
		parts[filepath.Base(file)] = "database" // with its -wal and -shm
	}
	places = append(places, datadisk.Place{Holds: "recordings", Dir: recordingSpoolDir(cfg)})
	if cfg.ObjectsBackend != objstore.BackendS3 {
		places = append(places, datadisk.Place{Holds: "recordings", Dir: cfg.RecordingDir()})
		maps.Copy(parts, map[string]string{
			recordingsPrefix: "recordings", releasesPrefix: "agents", releaseCachePrefix: "agents", operations.BuildsPrefix: "plugins",
			pluginsPrefix: "plugins", operations.HeldFilesPrefix: "files",
		})
	}
	return datadisk.New(places, cfg.DataDir, parts)
}

const diskWatchEvery = time.Minute

// diskWatch tells the channels of the server when a disk of it gets low, and
// again when it is almost full: while there is still room to store the message.
type diskWatch struct {
	db    *storage.DB
	disks func() []datadisk.Disk
	now   func() time.Time
}

// Run is a task of the leader.
func (w *diskWatch) Run(ctx context.Context) {
	tick := time.NewTicker(diskWatchEvery)
	defer tick.Stop()
	for {
		if err := w.check(ctx); err != nil && !storage.SaidOnce(err) {
			log.L.Warn("server.disk_watch_failed", "error", err.Error())
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (w *diskWatch) check(ctx context.Context) error {
	told := map[string]datadisk.Level{}
	if _, err := w.db.State(ctx, storage.StateDisksTold, &told); err != nil {
		return err
	}
	next := map[string]datadisk.Level{}
	var news []storage.EventDisk
	for _, d := range w.disks() {
		level := d.After(told[d.Path])
		if level != datadisk.Enough {
			next[d.Path] = level
		}
		if level.WorseThan(told[d.Path]) {
			news = append(news, storage.EventDisk{Path: d.Path, Level: string(level), FreeBytes: d.Free, TotalBytes: d.Total})
		}
	}
	if maps.Equal(told, next) {
		return nil
	}
	if err := w.db.NoteDisks(ctx, next, news, w.now()); err != nil {
		return err
	}
	for _, d := range news {
		log.L.Warn("server.disk_low", "path", d.Path, "level", d.Level, "free_bytes", d.FreeBytes, "total_bytes", d.TotalBytes)
	}
	return nil
}

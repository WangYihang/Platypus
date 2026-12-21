package storage

import (
	"context"
	"slices"
)

// On-disk formats and when a server may write them (#484).
//
// During a rolling upgrade two server versions share one database, so a
// row written in a format the older one cannot read breaks it. The rule:
// a new format is written only once every server sharing the database
// reads it. Each replica advertises the formats it reads in its
// server_replicas row (Replica.Formats); a writer asks DB.FormatReady
// before using one and keeps writing the old format until then. Readers
// keep accepting both. A single server (no --cluster) has no gate and
// switches at once.
//
// To add a format: name it here, add it to ReadableFormats in the
// release that learns to read it, and gate the writer on FormatReady.

// FormatEnvGzip: host_env_snapshots payloads of snapshotCompressMin bytes or
// more stored gzip-compressed (#465).
const FormatEnvGzip = "env-gzip"

// ReadableFormats lists the gated formats this build reads.
func ReadableFormats() []string { return []string{FormatEnvGzip} }

// FormatGate reports whether every server sharing the database reads
// format.
type FormatGate func(ctx context.Context, format string) bool

// SetFormatGate installs the multi-replica gate. Set once at startup,
// before the handle is used; without one every format is ready.
func (db *DB) SetFormatGate(g FormatGate) { db.formatGate = g }

// FormatReady reports whether this server may write format.
func (db *DB) FormatReady(ctx context.Context, format string) bool {
	if db.formatGate == nil {
		return true
	}
	return db.formatGate(ctx, format)
}

// FormatReadByAll reports whether every replica in live reads format.
// An empty list is not ready: a replica in a cluster sees at least its
// own row, so none means the presence is unknown.
func FormatReadByAll(live []Replica, format string) bool {
	if len(live) == 0 {
		return false
	}
	for _, r := range live {
		if !slices.Contains(r.Formats, format) {
			return false
		}
	}
	return true
}

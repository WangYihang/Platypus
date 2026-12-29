package storage

import (
	"context"
	"slices"
)

// When a server may write a new on-disk format
//
// During a rolling upgrade two versions share a database, and the older one
// cannot read a format it does not know. So a format is written only once
// every server reads it: each replica advertises what it reads
// (Replica.Formats) and a writer asks DB.FormatReady. Readers accept both. A
// single server switches at once.
//
// To add a format: name it here, add it to ReadableFormats in the release that
// learns to read it, and ask FormatReady before writing.

// FormatEnvGzip: host_env_snapshots payloads of snapshotCompressMin bytes or
// more stored gzip-compressed.
const FormatEnvGzip = "env-gzip"

// ReadableFormats lists the gated formats this build reads.
func ReadableFormats() []string {
	return []string{FormatEnvGzip, FormatSecondFactor, FormatMemberEnds, FormatPasskeys}
}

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

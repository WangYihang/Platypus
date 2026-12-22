package storage

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// maxOomKills is how many kills of a host are kept, the newest ones.
const maxOomKills = 500

// OomKill is a process the kernel of a host ended because memory ran out
// (#450).
type OomKill struct {
	HostID string
	// ID is unique on the host.
	ID string
	// At is when it happened and Received when the server heard of it.
	At, Received time.Time
	Process      string
	PID          int64
	MemoryBytes  int64
	// Service is the unit or container it belonged to, "" when unknown,
	// and ServiceLimit whether that reached its limit, not the host.
	Service                 string
	Container, ServiceLimit bool
	// Kills is above 0 when only the number is known.
	Kills int64
}

// OomKillsRepo stores the kills.
type OomKillsRepo struct{ db *sql.DB }

// OomKills returns the repo handle.
func (db *DB) OomKills() *OomKillsRepo { return &OomKillsRepo{db: db.DB} }

const oomKillColumns = "host_id, id, at, received_at, process, pid, memory_bytes, service, container, service_limit, kills"

// Insert stores kills. One that is known is ignored.
func (r *OomKillsRepo) Insert(ctx context.Context, kills []OomKill) error {
	values := make([][]any, len(kills))
	for i, k := range kills {
		values[i] = []any{
			k.HostID, k.ID, k.At.UnixMilli(), k.Received.UnixMilli(), k.Process, k.PID, k.MemoryBytes,
			k.Service, boolInt(k.Container), boolInt(k.ServiceLimit), k.Kills,
		}
	}
	_, err := insertRows(ctx, r.db, "host_oom_kills", oomKillColumns, "ON CONFLICT (host_id, id) DO NOTHING", values)
	return err
}

// List returns the kills of a host from since until before until, the
// newest first, and at most limit.
func (r *OomKillsRepo) List(ctx context.Context, hostID string, since, until time.Time, limit int) ([]OomKill, error) {
	return r.query(ctx, `host_id = ? AND at >= ? AND at < ? ORDER BY at DESC, id DESC LIMIT ?`,
		hostID, since.UnixMilli(), until.UnixMilli(), limit)
}

// Since returns the kills of some hosts since from, by host, the oldest
// first.
func (r *OomKillsRepo) Since(ctx context.Context, hostIDs []string, from time.Time) (map[string][]OomKill, error) {
	in, args := inList(hostIDs)
	kills, err := r.query(ctx, `host_id IN (`+in+`) AND at >= ? ORDER BY at, id`, append(args, from.UnixMilli())...)
	out := map[string][]OomKill{}
	for _, k := range kills {
		out[k.HostID] = append(out[k.HostID], k)
	}
	return out, err
}

func (r *OomKillsRepo) query(ctx context.Context, where string, args ...any) ([]OomKill, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT `+oomKillColumns+` FROM host_oom_kills WHERE `+where, args...) //nolint:gosec // G202: where is one of the constants above, with placeholders
	if err != nil {
		return nil, fmt.Errorf("host_oom_kills: list: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []OomKill
	for rows.Next() {
		var k OomKill
		var at, received int64
		if err := rows.Scan(&k.HostID, &k.ID, &at, &received, &k.Process, &k.PID, &k.MemoryBytes,
			&k.Service, &k.Container, &k.ServiceLimit, &k.Kills); err != nil {
			return nil, fmt.Errorf("host_oom_kills: scan: %w", err)
		}
		k.At, k.Received = time.UnixMilli(at).UTC(), time.UnixMilli(received).UTC()
		out = append(out, k)
	}
	return out, rows.Err()
}

// Purge deletes those from before cutoff and all but the newest of each
// host.
func (r *OomKillsRepo) Purge(ctx context.Context, cutoff time.Time) error {
	if _, err := r.db.ExecContext(ctx, `DELETE FROM host_oom_kills WHERE at < ? OR (host_id, id) IN (
		SELECT host_id, id FROM (
			SELECT host_id, id, ROW_NUMBER() OVER (PARTITION BY host_id ORDER BY at DESC, id DESC) AS n FROM host_oom_kills
		) AS ranked WHERE n > ?)`, cutoff.UnixMilli(), maxOomKills); err != nil {
		return fmt.Errorf("host_oom_kills: purge: %w", err)
	}
	return nil
}

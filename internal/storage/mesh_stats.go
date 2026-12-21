package storage

import (
	"context"
	"database/sql"
	"time"
)

// MeshLinkStat is one row in the mesh_link_stats time-series table.
// Counters are cumulative across the link's life; the downsampler
// turns them into rates when serving history requests.
type MeshLinkStat struct {
	At        time.Time
	ProjectID string
	NodeA     string
	NodeB     string
	BytesIn   int64
	BytesOut  int64
	MsgsIn    int64
	MsgsOut   int64
	RTTNs     *int64
}

// MachineStat is one row in the machine_stats time-series table.
type MachineStat struct {
	At         time.Time
	HostID     string
	ProjectID  string
	CPUPercent *float64
	MemPercent *float64
}

// MeshStatsRepo is the storage handle for both topology time-series
// tables. They share access patterns (point-in-time insert, range
// query, GC-by-age) so they live together.
type MeshStatsRepo struct{ db *sql.DB }

// MeshStats exposes the repo. Matches the other `db.Xxx()` helpers.
func (db *DB) MeshStats() *MeshStatsRepo { return &MeshStatsRepo{db: db.DB} }

// InsertLinkStats writes a batch of link samples in one transaction.
// Empty slice is a no-op. Inserts ignore duplicates on the primary
// key (ts, project_id, node_a, node_b) — the 1 Hz coalescer in core
// guarantees monotonic timestamps, but retries after a crash or
// clock skew shouldn't crash the writer.
func (r *MeshStatsRepo) InsertLinkStats(ctx context.Context, rows []MeshLinkStat) error {
	if len(rows) == 0 {
		return nil
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	rollback := true
	defer func() {
		if rollback {
			_ = tx.Rollback()
		}
	}()
	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO mesh_link_stats
		  (ts, project_id, node_a, node_b, bytes_in, bytes_out, msgs_in, msgs_out, rtt_ns)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT DO NOTHING`)
	if err != nil {
		return err
	}
	defer func() { _ = stmt.Close() }()
	for _, row := range rows {
		a, b := canonicalPair(row.NodeA, row.NodeB)
		var rtt interface{}
		if row.RTTNs != nil {
			rtt = *row.RTTNs
		}
		if _, err := stmt.ExecContext(ctx, row.At.UTC(), row.ProjectID, a, b,
			row.BytesIn, row.BytesOut, row.MsgsIn, row.MsgsOut, rtt); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	rollback = false
	return nil
}

// InsertMachineStats writes a batch of machine samples.
func (r *MeshStatsRepo) InsertMachineStats(ctx context.Context, rows []MachineStat) error {
	if len(rows) == 0 {
		return nil
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	rollback := true
	defer func() {
		if rollback {
			_ = tx.Rollback()
		}
	}()
	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO machine_stats
		  (ts, host_id, project_id, cpu_percent, mem_percent)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT DO NOTHING`)
	if err != nil {
		return err
	}
	defer func() { _ = stmt.Close() }()
	for _, row := range rows {
		var cpu, mem interface{}
		if row.CPUPercent != nil {
			cpu = *row.CPUPercent
		}
		if row.MemPercent != nil {
			mem = *row.MemPercent
		}
		if _, err := stmt.ExecContext(ctx, row.At.UTC(), row.HostID, row.ProjectID, cpu, mem); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	rollback = false
	return nil
}

// LinkHistoryOpts narrows ListLinkHistory. MaxPoints, when > 0, asks
// the repo to downsample the result server-side so the frontend
// always receives a bounded number of points: evenly spaced rows,
// first and last included, picked as the rows stream by, so memory
// stays bounded by MaxPoints however wide the window (#518).
type LinkHistoryOpts struct {
	Since     time.Time
	Until     time.Time
	MaxPoints int
}

// ListLinkHistory returns the rows for a single undirected edge
// within the given window, oldest first. Canonicalises node order
// before querying so callers don't have to.
func (r *MeshStatsRepo) ListLinkHistory(ctx context.Context, projectID, nodeA, nodeB string, opts LinkHistoryOpts) ([]MeshLinkStat, error) {
	a, b := canonicalPair(nodeA, nodeB)
	from := `FROM mesh_link_stats WHERE project_id = ? AND node_a = ? AND node_b = ? AND ts >= ? AND ts <= ?`
	args := []any{projectID, a, b, opts.Since.UTC(), opts.Until.UTC()}
	return sampleRows(ctx, r.db, `SELECT ts, project_id, node_a, node_b, bytes_in, bytes_out, msgs_in, msgs_out, rtt_ns `,
		from, args, opts.MaxPoints, func(row rowScanner) (MeshLinkStat, error) {
			var s MeshLinkStat
			var rtt sql.NullInt64
			err := row.Scan(&s.At, &s.ProjectID, &s.NodeA, &s.NodeB, &s.BytesIn, &s.BytesOut, &s.MsgsIn, &s.MsgsOut, &rtt)
			if rtt.Valid {
				v := rtt.Int64
				s.RTTNs = &v
			}
			return s, err
		})
}

// MachineHistoryOpts narrows ListMachineHistory, same shape as
// LinkHistoryOpts.
type MachineHistoryOpts = LinkHistoryOpts

// ListMachineHistory returns CPU/memory samples for a single host in
// the given window, oldest first.
func (r *MeshStatsRepo) ListMachineHistory(ctx context.Context, hostID string, opts MachineHistoryOpts) ([]MachineStat, error) {
	from := `FROM machine_stats WHERE host_id = ? AND ts >= ? AND ts <= ?`
	args := []any{hostID, opts.Since.UTC(), opts.Until.UTC()}
	return sampleRows(ctx, r.db, `SELECT ts, host_id, project_id, cpu_percent, mem_percent `,
		from, args, opts.MaxPoints, func(row rowScanner) (MachineStat, error) {
			var s MachineStat
			var cpu, mem sql.NullFloat64
			err := row.Scan(&s.At, &s.HostID, &s.ProjectID, &cpu, &mem)
			if cpu.Valid {
				v := cpu.Float64
				s.CPUPercent = &v
			}
			if mem.Valid {
				v := mem.Float64
				s.MemPercent = &v
			}
			return s, err
		})
}

// sampleRows reads `selectCols from ORDER BY ts`, keeping at most max
// rows (max <= 0: all) evenly spaced, first and last included. A COUNT
// over the same rows fixes the spacing; rows between kept ones are
// skipped without being decoded.
func sampleRows[T any](ctx context.Context, db *sql.DB, selectCols, from string, args []any, max int,
	scan func(rowScanner) (T, error),
) ([]T, error) {
	n := 0
	if max > 0 {
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) `+from, args...).Scan(&n); err != nil {
			return nil, err
		}
	}
	rows, err := db.QueryContext(ctx, selectCols+from+` ORDER BY ts ASC`, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	keep := sampler(n, max)
	var out []T
	for i := 0; rows.Next(); i++ {
		if !keep(i) {
			continue
		}
		v, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// sampler reports, for row indexes 0, 1, … of n in order, whether to
// keep the row so that max of them are kept, evenly spaced, the first
// and the last included. With max <= 0 or n <= max, every row is kept.
func sampler(n, max int) func(i int) bool {
	if max <= 0 || n <= max {
		return func(int) bool { return true }
	}
	if max == 1 {
		return func(i int) bool { return i == 0 }
	}
	step := float64(n-1) / float64(max-1)
	k := 0
	return func(i int) bool {
		if k < max && i == int(float64(k)*step) {
			k++
			return true
		}
		return false
	}
}

// GCOlderThan deletes rows from both tables older than cutoff.
// Returns the total row count removed across both tables.
func (r *MeshStatsRepo) GCOlderThan(ctx context.Context, cutoff time.Time) (int64, error) {
	c := cutoff.UTC()
	a, err := r.db.ExecContext(ctx, `DELETE FROM mesh_link_stats WHERE ts < ?`, c)
	if err != nil {
		return 0, err
	}
	na, _ := a.RowsAffected()
	b, err := r.db.ExecContext(ctx, `DELETE FROM machine_stats WHERE ts < ?`, c)
	if err != nil {
		return na, err
	}
	nb, _ := b.RowsAffected()
	return na + nb, nil
}

func canonicalPair(a, b string) (string, string) {
	if a > b {
		return b, a
	}
	return a, b
}

package storage

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// historyChunk is the number of rows one INSERT writes: at under 20
// bound parameters a row it stays far under SQLite's and PostgreSQL's
// limits. One statement per row cost a round trip per row on
// PostgreSQL, about 175 ms for a page of 500 entries, all of it under
// the database-wide write lock (#480).
const historyChunk = 100

// insertRows inserts rows into table, historyChunk at a time, and
// returns how many were written. table, cols and conflict (an ON
// CONFLICT clause or "") are constants; every value is bound. With the
// database itself for tx, each statement commits.
func insertRows(ctx context.Context, tx execer, table, cols, conflict string, rows [][]any) (int64, error) {
	var total int64
	for len(rows) > 0 {
		chunk := rows[:min(historyChunk, len(rows))]
		rows = rows[len(chunk):]
		args := make([]any, 0, len(chunk)*len(chunk[0]))
		for _, r := range chunk {
			args = append(args, r...)
		}
		q := `INSERT INTO ` + table + ` (` + cols + `) VALUES ` + valuesList(len(chunk), "("+placeholders(len(chunk[0]))+")") + ` ` + conflict //nolint:gosec // G202: constant fragments, values bound
		res, err := tx.ExecContext(ctx, q, args...)
		if err != nil {
			return total, fmt.Errorf("%s: insert %d rows: %w", table, len(chunk), err)
		}
		n, _ := res.RowsAffected()
		total += n
	}
	return total, nil
}

// valuesList is n copies of row, a parenthesised row of placeholders.
func valuesList(n int, row string) string {
	return strings.Repeat(row+", ", n-1) + row
}

// deleteWhere deletes the rows of table that match where, batch at a
// time so a large purge never holds the write lock for long. Returns the
// rows deleted. Safe to run from several replicas at once: each batch
// deletes what is still there. table and where are constants.
func deleteWhere(ctx context.Context, db *sql.DB, table, where string, args []any, batch int) (int64, error) {
	if batch <= 0 {
		batch = 5000
	}
	q := `DELETE FROM ` + table + ` WHERE id IN (SELECT id FROM ` + table + ` WHERE ` + where + ` LIMIT ?)` //nolint:gosec // G202: constant names
	args = append(args[:len(args):len(args)], batch)
	var total int64
	for {
		res, err := db.ExecContext(ctx, q, args...)
		if err != nil {
			return total, fmt.Errorf("%s: delete old rows: %w", table, err)
		}
		n, _ := res.RowsAffected()
		total += n
		if n < int64(batch) {
			return total, nil
		}
	}
}

// trimPerHost keeps the first maxPerHost rows of each host in order,
// and returns the rows deleted and the hosts that had more. table and
// order are constants.
func trimPerHost(ctx context.Context, db *sql.DB, table, order string, maxPerHost int) (int64, []string, error) {
	if maxPerHost <= 0 {
		return 0, nil, nil
	}
	over, err := hostsOver(ctx, db, table, maxPerHost)
	if err != nil {
		return 0, nil, err
	}
	// Delete what ranks past the newest maxPerHost rows rather than
	// n-maxPerHost oldest: a concurrent trim or delete then never takes
	// the host below the cap.
	q := `DELETE FROM ` + table + ` WHERE id IN (SELECT id FROM ` + table + ` WHERE host_id = ? ORDER BY ` + order + ` LIMIT ? OFFSET ?)` //nolint:gosec // G202: constant names
	var total int64
	hosts := make([]string, 0, len(over))
	for host, n := range over {
		res, err := db.ExecContext(ctx, q, host, n, maxPerHost)
		if err != nil {
			return total, hosts, fmt.Errorf("%s: trim %s: %w", table, host, err)
		}
		d, _ := res.RowsAffected()
		total += d
		hosts = append(hosts, host)
	}
	return total, hosts, nil
}

// hostsOver returns the hosts holding more than limit rows of table,
// with their counts.
func hostsOver(ctx context.Context, db *sql.DB, table string, limit int) (map[string]int, error) {
	rows, err := db.QueryContext(ctx, `SELECT host_id, COUNT(*) FROM `+table+` GROUP BY host_id HAVING COUNT(*) > ?`, limit) //nolint:gosec // G202: constant name
	if err != nil {
		return nil, fmt.Errorf("%s: count per host: %w", table, err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]int{}
	for rows.Next() {
		var (
			host string
			n    int
		)
		if err := rows.Scan(&host, &n); err != nil {
			return nil, fmt.Errorf("%s: scan count: %w", table, err)
		}
		out[host] = n
	}
	return out, rows.Err()
}

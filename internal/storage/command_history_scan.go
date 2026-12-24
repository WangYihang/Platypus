package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// scanGain: SQLite reads at least this many times as many entries in a time
// when it goes through the table, and not from an index to each entry, as the
// commands are only in the table. Measured: docs/design/performance.md.
const scanGain = 3

const (
	historyTable = "host_command_history"
	// historyScan is for SQLite, whose planner always takes the index.
	historyScan = historyTable + " NOT INDEXED"
)

// scans reports whether going through the whole table finds the matches of f
// sooner than an index does: only for a project that has a large part of it.
func (r *CommandHistoryRepo) scans(ctx context.Context, f CommandHistorySearch) (bool, error) {
	if !r.sqlite || strings.TrimSpace(f.Query) == "" || len(f.HostIDs) > 0 || f.Visible != nil {
		return false, nil
	}
	// The rowids count the entries, and too many where some were deleted: the
	// index is taken then. This reads no more than that part of the index.
	var found int
	err := r.db.QueryRowContext(ctx, `SELECT 1 FROM host_command_history WHERE project_id = ? LIMIT 1 OFFSET COALESCE(
		(SELECT MAX(rowid) FROM host_command_history) - (SELECT MIN(rowid) FROM host_command_history), 0) / ?`,
		f.ProjectID, scanGain).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("host_command_history: size: %w", err)
	}
	return true, nil
}

// scanPage is page through the whole table. It counts first, as that says how
// far the index would have to be read for the page.
func (r *CommandHistoryRepo) scanPage(ctx context.Context, where string, args []any, limit, offset int) (*CommandHistoryPage, error) {
	page := &CommandHistoryPage{Entries: []CommandHistoryEntry{}, Limit: limit, Offset: max(offset, 0)}
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+historyScan+` WHERE `+where, args...).Scan(&page.Total); err != nil {
		return nil, fmt.Errorf("host_command_history: count: %w", err)
	}
	if page.Offset >= page.Total {
		return page, nil
	}
	from := historyTable
	if (page.Offset+limit)*scanGain > page.Total {
		from = historyScan
	}
	var err error
	page.Entries, err = queryRows(ctx, r.db, `SELECT `+historyCols+` FROM `+from+` WHERE `+where+` ORDER BY `+historyOrder+` LIMIT ? OFFSET ?`,
		slices.Concat(args, []any{limit, page.Offset}), limit, scanHistoryValue)
	if err != nil {
		return nil, fmt.Errorf("host_command_history: list: %w", err)
	}
	return page, nil
}

package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// hostRows lists the rows of an inventory table that has a host's items
// by (host_id, seq). table and cols are constants.
type hostRows[T any] struct {
	table, cols string
	scan        func(rowScanner) (*T, error)
	seq         func(*T) int64
}

// page returns one page of the host's rows and how many match in all.
// where is empty or begins with AND, and is made of constants.
func (l hostRows[T]) page(
	ctx context.Context, db *sql.DB, hostID, where string, args []any, page PageOpts,
) ([]*T, string, int, error) {
	if hostID == "" {
		return nil, "", 0, errors.New(l.table + ": a host is required")
	}
	where = "host_id = ?" + where
	args = append([]any{hostID}, args...)
	var total int
	//nolint:gosec // G202: constant fragments, values bound
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+l.table+` WHERE `+where, args...).Scan(&total); err != nil {
		return nil, "", 0, fmt.Errorf("%s: count: %w", l.table, err)
	}
	if page.Cursor != "" {
		key, err := decodeCursor(page.Cursor, 1)
		if err != nil {
			return nil, "", 0, err
		}
		seq, err := keyInt(key[0])
		if err != nil {
			return nil, "", 0, err
		}
		where += " AND seq > ?"
		args = append(slices.Clip(args), seq)
	}
	q := `SELECT ` + l.cols + ` FROM ` + l.table + ` WHERE ` + where + ` ORDER BY seq` //nolint:gosec // G202: constant fragments, values bound
	rows, next, err := queryPage(ctx, db, q, args, page.Size(), l.scan, func(v *T) []string {
		return []string{intKey(l.seq(v))}
	})
	if err != nil {
		return nil, "", 0, fmt.Errorf("%s: %w", l.table, err)
	}
	return rows, next, total, nil
}

// equal adds that col is v, unless v is empty.
func equal(where string, args []any, col, v string) (string, []any) {
	if v == "" {
		return where, args
	}
	return where + " AND " + col + " = ?", append(args, v)
}

// anyLike adds that one of cols contains the text, in any case, unless it
// is empty.
func anyLike(where string, args []any, text string, cols []string) (string, []any) {
	text = strings.TrimSpace(text)
	if text == "" {
		return where, args
	}
	likes := make([]string, len(cols))
	for i, col := range cols {
		likes[i] = "LOWER(" + col + ") LIKE ? ESCAPE '!'"
		args = append(args, "%"+escapeLike(strings.ToLower(text))+"%")
	}
	return where + " AND (" + strings.Join(likes, " OR ") + ")", args
}

// flagColumn is how a row keeps its flags: ",a,b,", or nothing.
func flagColumn(flags []string) string {
	if len(flags) == 0 {
		return ""
	}
	return "," + strings.Join(flags, ",") + ","
}

// flagged adds that the flags column has any flag, or this one.
func flagged(where string, args []any, isAny bool, flag string) (string, []any) {
	if isAny {
		where += " AND flags <> ''"
	}
	if flag != "" {
		where += " AND flags LIKE ? ESCAPE '!'"
		args = append(args, "%,"+escapeLike(flag)+",%")
	}
	return where, args
}

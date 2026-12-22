package storage

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
	"time"
)

// Every list that grows with data pages the same way, for every caller
// (REST, MCP, the web UI): a page holds DefaultPageLimit rows unless
// the caller asks for fewer or more, and never more than MaxPageLimit.
// A page ends with an opaque next cursor, "" on the last page (#518).
const (
	DefaultPageLimit = 50
	MaxPageLimit     = 200
)

// PageOpts asks for one page of a keyset-paged list.
type PageOpts struct {
	// Limit is the page size: <= 0 means DefaultPageLimit, and it is
	// capped at MaxPageLimit.
	Limit int
	// Cursor is the next cursor of the previous page; "" starts at
	// the first row.
	Cursor string
}

// Size is the page size Limit asks for, defaulted and capped.
func (p PageOpts) Size() int {
	switch {
	case p.Limit <= 0:
		return DefaultPageLimit
	case p.Limit > MaxPageLimit:
		return MaxPageLimit
	}
	return p.Limit
}

// encodeCursor packs the sort key of a page's last row into an opaque,
// URL-safe cursor.
func encodeCursor(key ...string) string {
	raw, _ := json.Marshal(key)
	return base64.RawURLEncoding.EncodeToString(raw)
}

// decodeCursor unpacks a cursor of n key parts. A cursor that does not
// decode is ErrInvalidCursor.
func decodeCursor(s string, n int) ([]string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidCursor, err)
	}
	var key []string
	if err := json.Unmarshal(raw, &key); err != nil || len(key) != n {
		return nil, fmt.Errorf("%w: want %d parts", ErrInvalidCursor, n)
	}
	return key, nil
}

// cutPage trims rows, read with LIMIT size+1, to size and returns the
// cursor of the next page: the key of the last row kept, or "" when
// there was no extra row.
func cutPage[T any](rows []T, size int, key func(T) []string) ([]T, string) {
	if len(rows) <= size {
		return rows, ""
	}
	rows = rows[:size]
	return rows, encodeCursor(key(rows[size-1])...)
}

// intKey and keyInt carry an integer in a cursor.
func intKey(n int64) string { return strconv.FormatInt(n, 10) }

func keyInt(s string) (int64, error) {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%w: %v", ErrInvalidCursor, err)
	}
	return n, nil
}

// timeKey and keyTime carry a timestamp in a cursor.
func timeKey(t time.Time) string { return intKey(t.UTC().UnixNano()) }

func keyTime(s string) (time.Time, error) {
	ns, err := keyInt(s)
	if err != nil {
		return time.Time{}, err
	}
	return time.Unix(0, ns).UTC(), nil
}

// inList is the placeholders of an IN (...) list of vals, and its args.
func inList[S ~string](vals []S) (string, []any) {
	args := make([]any, len(vals))
	for i, v := range vals {
		args[i] = string(v)
	}
	return placeholders(len(vals)), args
}

// afterTimeID is the keyset predicate of a list ordered by (timeCol
// DESC, idCol DESC) that resumes after cursor (no predicate for "").
func afterTimeID(cursor, timeCol, idCol string) (string, []any, error) {
	return afterKeyID(cursor, timeCol, idCol, keyTime)
}

// afterKeyID is afterTimeID for a column of any type; parse reads its
// value from the cursor (keyInt for Unix milliseconds).
func afterKeyID[K any](cursor, col, idCol string, parse func(string) (K, error)) (string, []any, error) {
	if cursor == "" {
		return "", nil, nil
	}
	key, err := decodeCursor(cursor, 2)
	if err != nil {
		return "", nil, err
	}
	at, err := parse(key[0])
	if err != nil {
		return "", nil, err
	}
	// The leading col <= ? is implied by the rest; it is a range
	// the index on col can seek to, where the OR alone makes the
	// planner read the list from the top and filter (#518).
	return col + ` <= ? AND (` + col + ` < ? OR (` + col + ` = ? AND ` + idCol + ` < ?))`, []any{at, at, at, key[1]}, nil
}

// queryPage runs q, a SELECT ending in its ORDER BY, for one page of
// size rows: it reads size+1 rows with scan and cuts them with cutPage.
func queryPage[T any](ctx context.Context, db *sql.DB, q string, args []any, size int,
	scan func(rowScanner) (T, error), key func(T) []string,
) ([]T, string, error) {
	rows, err := db.QueryContext(ctx, q+` LIMIT ?`, append(args, size+1)...)
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = rows.Close() }()
	out := make([]T, 0, size+1)
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, "", err
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	out, next := cutPage(out, size, key)
	return out, next, nil
}

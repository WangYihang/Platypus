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

// SortOpts is the order a caller asks a list for: Sort is a name the
// list knows, "" for its default order, which ignores Desc.
type SortOpts struct {
	Sort string
	Desc bool
}

// listOrder is one order of a list: by expr, ties by id, both in the
// same direction. parse reads expr's value from a cursor.
type listOrder struct {
	name  string
	expr  string
	parse func(string) (any, error)
	desc  bool
}

// newestFirst is the default order of a list of things that started.
func newestFirst(name, expr string) listOrder {
	return listOrder{name: name, expr: expr, parse: anyKey(keyTime), desc: true}
}

// pickOrder is the order of orders that o asks for, or def.
func pickOrder(o SortOpts, def listOrder, orders ...listOrder) (listOrder, error) {
	if o.Sort == "" {
		return def, nil
	}
	for _, by := range append(orders, def) {
		if by.name == o.Sort {
			by.desc = o.Desc
			return by, nil
		}
	}
	return def, fmt.Errorf("%w: %q", ErrInvalidSort, o.Sort)
}

func (by listOrder) sql() string {
	if by.desc {
		return ` ORDER BY ` + by.expr + ` DESC, id DESC`
	}
	return ` ORDER BY ` + by.expr + `, id`
}

// cursor is the key of a row whose expr is value. It names the order, so
// a cursor cannot resume a list in another one.
func (by listOrder) cursor(value, id string) []string {
	return []string{by.name + strconv.FormatBool(by.desc), value, id}
}

// after is the predicate that a row comes after cursor, "" for the first
// page.
func (by listOrder) after(cursor string) (string, []any, error) {
	if cursor == "" {
		return "", nil, nil
	}
	key, err := decodeCursor(cursor, 3)
	if err != nil {
		return "", nil, err
	}
	if key[0] != by.cursor("", "")[0] {
		return "", nil, fmt.Errorf("%w: it is of a list in another order", ErrInvalidCursor)
	}
	v, err := by.parse(key[1])
	if err != nil {
		return "", nil, err
	}
	op := ">"
	if by.desc {
		op = "<"
	}
	// As in afterKeyID, the implied leading comparison lets an index seek.
	return by.expr + ` ` + op + `= ? AND (` + by.expr + ` ` + op + ` ? OR (` + by.expr + ` = ? AND id ` + op + ` ?))`,
		[]any{v, v, v, key[2]}, nil
}

// queryPage runs q, a SELECT ending in its ORDER BY, for one page of
// size rows: it reads size+1 rows with scan and cuts them with cutPage.
func queryPage[T any](ctx context.Context, db *sql.DB, q string, args []any, size int,
	scan func(rowScanner) (T, error), key func(T) []string,
) ([]T, string, error) {
	return queryPageOf(ctx, db, q, args, size, nil, scan, key)
}

// queryPageOf is queryPage of the rows for which visible is true, nil for all.
// visible must not use the database.
func queryPageOf[T any](ctx context.Context, db *sql.DB, q string, args []any, size int,
	visible func(T) bool, scan func(rowScanner) (T, error), key func(T) []string,
) ([]T, string, error) {
	if visible == nil {
		q, args = q+` LIMIT ?`, append(args, size+1)
	}
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = rows.Close() }()
	out := make([]T, 0, size+1)
	for len(out) <= size && rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, "", err
		}
		if visible == nil || visible(v) {
			out = append(out, v)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	out, next := cutPage(out, size, key)
	return out, next, nil
}

// queryRows reads all that q returns, about n rows.
func queryRows[T any](ctx context.Context, db queryer, q string, args []any, n int, scan func(rowScanner) (T, error)) ([]T, error) {
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]T, 0, n)
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

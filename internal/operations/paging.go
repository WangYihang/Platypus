package operations

import (
	"context"
	"errors"
	"strconv"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/storage"
)

// ListPage is the keyset pagination of a list, as the query string
// gives it: Limit a non-negative integer (0 or empty: the default
// page), Cursor an opaque next_cursor of a previous page. Every caller,
// REST included, gets storage.DefaultPageLimit rows by default and at
// most storage.MaxPageLimit (#518).
type ListPage struct {
	Limit  string `json:"limit,omitempty" jsonschema:"Page size, a non-negative integer (default 50, max 200)."`
	Cursor string `json:"cursor,omitempty" jsonschema:"next_cursor of the previous page."`
}

// page validates the page into storage options.
func (p ListPage) page() (storage.PageOpts, error) {
	opts := storage.PageOpts{Cursor: p.Cursor}
	if p.Limit != "" {
		n, err := strconv.Atoi(p.Limit)
		if err != nil || n < 0 {
			return opts, Errorf(apierror.CodeInvalidArgument, "limit must be a non-negative integer")
		}
		opts.Limit = n
	}
	return opts, nil
}

// Size is the page size the query asks for, 0 for the default; a
// limit that is not a non-negative integer is an invalid argument.
func (p ListPage) Size() (int, error) {
	opts, err := p.page()
	return opts.Limit, err
}

// listError classifies the failure of a paged read: a cursor that
// does not decode is the caller's mistake, anything else is internal.
func listError(msg string, err error) error {
	if errors.Is(err, storage.ErrInvalidCursor) {
		return Errorf(apierror.CodeInvalidArgument, "invalid cursor")
	}
	if errors.Is(err, storage.ErrInvalidSort) {
		return Errorf(apierror.CodeInvalidArgument, "the list has no such sort")
	}
	return &Error{Kind: apierror.CodeInternal, Msg: msg, Err: err}
}

// SortBy is the order a caller asks a list for: Sort is "" for the
// list's own order, which ignores Desc.
type SortBy struct {
	Sort string `json:"-"`
	Desc bool   `json:"-"`
}

func (o SortBy) opts() storage.SortOpts { return storage.SortOpts(o) }

// hostNames names the hosts of rows, whatever has an id of one.
func hostNames[T any](ctx context.Context, s *Service, rows []T, hostID func(T) string) (map[string]string, error) {
	names, err := s.db.Hosts().Names(ctx, distinct(rows, hostID))
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "name hosts", Err: err}
	}
	return names, nil
}

// distinct are the ids of rows, each once and without "".
func distinct[T any](rows []T, id func(T) string) []string {
	seen := map[string]bool{"": true}
	var ids []string
	for _, r := range rows {
		if v := id(r); !seen[v] {
			seen[v] = true
			ids = append(ids, v)
		}
	}
	return ids
}

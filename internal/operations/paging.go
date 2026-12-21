package operations

import (
	"errors"
	"strconv"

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
			return opts, Errorf(KindInvalidArgument, "limit must be a non-negative integer")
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
		return Errorf(KindInvalidArgument, "invalid cursor")
	}
	return &Error{Kind: KindInternal, Msg: msg, Err: err}
}

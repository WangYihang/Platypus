package platypus

import (
	"context"
	"iter"

	"github.com/WangYihang/Platypus/sdk/go/v2/api"
)

// list goes through the items of all pages. get asks for the page of the
// client's project at cursor.
func list[P api.Page, T any](ctx context.Context, c *Client, get func(project, cursor string) (P, error), items func(P) []T) iter.Seq2[*T, error] {
	return func(yield func(*T, error) bool) {
		project, err := c.ProjectID(ctx)
		if err != nil {
			yield(nil, err)
			return
		}
		pages := api.Pages(func(cursor string) (P, error) { return get(project, cursor) })
		for page, err := range pages {
			if err != nil {
				yield(nil, err)
				return
			}
			rows := items(page)
			for i := range rows {
				if !yield(&rows[i], nil) {
					return
				}
			}
		}
	}
}

// convert makes of each item what the caller gets.
func convert[T, R any](items iter.Seq2[*T, error], to func(*T) *R) iter.Seq2[*R, error] {
	return func(yield func(*R, error) bool) {
		for item, err := range items {
			if err != nil {
				yield(nil, err)
				return
			}
			if !yield(to(item), nil) {
				return
			}
		}
	}
}

// failed is a list that is only an error.
func failed[R any](err error) iter.Seq2[*R, error] {
	return func(yield func(*R, error) bool) { yield(nil, err) }
}

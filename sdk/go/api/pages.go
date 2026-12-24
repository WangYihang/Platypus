package api

import "iter"

// Page is an answer with one page of a list.
type Page interface{ nextCursor() string }

// Pages gets one page of a list after the other. get asks for the page at
// cursor, which is empty for the first. After an error there is no more.
func Pages[P Page](get func(cursor string) (P, error)) iter.Seq2[P, error] {
	return func(yield func(P, error) bool) {
		for cursor := ""; ; {
			p, err := get(cursor)
			if !yield(p, err) || err != nil {
				return
			}
			if cursor = p.nextCursor(); cursor == "" {
				return
			}
		}
	}
}

package inventory

import (
	"fmt"
	"time"
)

// pageMaxBytes is the page size asked of the collectors that page by a
// cursor: far enough under the 1 MiB of an agent link reply.
const pageMaxBytes = 400_000

// walkPages calls fetch for a collector's pages, starting at cursor,
// until it says that there are no more. It returns why it stopped before
// that: after maxPages, when budget is used up, or because the cursor
// did not move.
func walkPages(cursor string, maxPages int, budget time.Duration, fetch func(cursor string) (next string, done bool, err error)) (stopped string, err error) {
	start := time.Now()
	for page := 0; ; page++ {
		switch {
		case page == maxPages:
			return fmt.Sprintf("stopped after %d pages", page), nil
		case time.Since(start) > budget:
			return fmt.Sprintf("stopped after %s", budget), nil
		}
		next, done, err := fetch(cursor)
		if err != nil || done {
			return "", err
		}
		if next == "" || next == cursor {
			return "the collector's cursor did not move", nil
		}
		cursor = next
	}
}

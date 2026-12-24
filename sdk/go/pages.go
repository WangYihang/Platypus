package platypus

import (
	"context"
	"iter"
	"time"
)

type page interface{ nextCursor() string }

// Pages gets one page of a list after the other. get asks for the page at
// cursor, which is empty for the first. After an error there is no more.
func Pages[P page](get func(cursor string) (P, error)) iter.Seq2[P, error] {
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

const taskInterval = 2 * time.Second

// WaitForTask waits until a bulk task has finished and returns it. id is the
// ID of the BulkTaskView that started it with Async. The task itself goes on
// when ctx ends.
func (c *Client) WaitForTask(ctx context.Context, project, id string) (*BulkTaskView, error) {
	for {
		task, err := c.BulkTaskGet(ctx, project, id)
		if err != nil || task.State == "finished" {
			return task, err
		}
		if err := c.wait(ctx, taskInterval); err != nil {
			return nil, err
		}
	}
}

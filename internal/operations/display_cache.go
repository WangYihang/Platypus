package operations

import (
	"context"
	"sync"
	"time"
)

const (
	// displayFresh is how long displays of the same project share an answer.
	displayFresh = 10 * time.Second
	// displayForgotten is when nobody looks any more.
	displayForgotten = 10 * time.Minute
)

// displayCache keeps the numbers of projects that displays show, so that ten
// displays cost about as much as one. Whether a display may have them is
// decided before, for every request.
type displayCache struct {
	mu      sync.Mutex
	entries map[string]*displayEntry
}

type displayEntry struct {
	// making is held by the one who asks the database.
	making chan struct{}
	// at is when the answer was read, or the entry made.
	at     time.Time
	answer *Display
}

// get is the answer for key, read anew when it is old. read gets the old one.
func (d *displayCache) get(ctx context.Context, key string, read func(context.Context, *Display) (*Display, error)) (*Display, error) {
	e := d.entry(key)
	select {
	case e.making <- struct{}{}:
		defer func() { <-e.making }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if e.answer != nil && time.Since(e.at) < displayFresh {
		return e.answer, nil
	}
	answer, err := read(ctx, e.answer)
	if err != nil {
		return nil, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	e.at, e.answer = time.Now(), answer
	return answer, nil
}

func (d *displayCache) entry(key string) *displayEntry {
	d.mu.Lock()
	defer d.mu.Unlock()
	for k, e := range d.entries {
		if time.Since(e.at) > displayForgotten {
			delete(d.entries, k)
		}
	}
	if d.entries == nil {
		d.entries = map[string]*displayEntry{}
	}
	e := d.entries[key]
	if e == nil {
		e = &displayEntry{making: make(chan struct{}, 1), at: time.Now()}
		d.entries[key] = e
	}
	return e
}

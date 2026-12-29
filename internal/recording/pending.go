package recording

import (
	"context"
	"sync"
)

// pending counts what the shutdown waits for. More may begin while it waits,
// from none too, which a sync.WaitGroup does not allow: a request that ends late
// still completes its recording.
type pending struct {
	mu   sync.Mutex
	n    int
	none chan struct{} // closed when n is 0 again, nil if nobody waits
}

// begin counts one more, until done.
func (p *pending) begin() (done func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.n++
	return sync.OnceFunc(func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.n--; p.n == 0 && p.none != nil {
			close(p.none)
			p.none = nil
		}
	})
}

// run does f in the background.
func (p *pending) run(f func()) {
	done := p.begin()
	go func() {
		defer done()
		f()
	}()
}

// wait returns when nothing is pending, or with the error of ctx.
func (p *pending) wait(ctx context.Context) error {
	p.mu.Lock()
	if p.n == 0 {
		p.mu.Unlock()
		return nil
	}
	if p.none == nil {
		p.none = make(chan struct{})
	}
	none := p.none
	p.mu.Unlock()
	select {
	case <-none:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

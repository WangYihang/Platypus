package share

import (
	"context"
	"encoding/json"
	"slices"
	"sync"
)

// maxWaiting is what a slow reader may leave unread, and messageCost what a
// message costs beside its bytes: many small ones count too.
const (
	maxWaiting  = 1 << 20
	messageCost = 64
)

// Message is a message for a page: output, or text about who is there.
type Message struct {
	Text bool
	Data []byte
	// picture: it may be left out if a full one follows.
	picture bool
}

func text(v any) Message {
	b, _ := json.Marshal(v) // nothing in here can fail
	return Message{Text: true, Data: b}
}

// queue holds the messages for one page. Nobody waits for the page: a queue that
// is full is closed.
type queue struct {
	mu      sync.Mutex
	waiting []Message
	bytes   int // without pictures
	drawn   int // of pictures
	// gate is where the reader has to wait for the first screen, or -1.
	gate   int
	why    string
	closed bool
	news   chan struct{}
}

func newQueue() *queue { return &queue{gate: -1, news: make(chan struct{}, 1)} }

func (q *queue) push(m Message) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return
	}
	q.bytes += len(m.Data) + messageCost
	if q.bytes > maxWaiting {
		q.shut(Behind)
		q.waiting = nil
		return
	}
	q.waiting = append(q.waiting, m)
	q.wake()
}

// pushPicture is push, but a queue that is full loses its pictures instead. One
// always fits, however large.
func (q *queue) pushPicture(p []byte) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return true
	}
	size := len(p) + messageCost
	if q.drawn > 0 && q.drawn+size > maxPictures {
		q.waiting = slices.DeleteFunc(q.waiting, func(m Message) bool { return m.picture })
		q.drawn = 0
		return false
	}
	q.drawn += size
	q.waiting = append(q.waiting, Message{Data: p, picture: true})
	q.wake()
	return true
}

// hold makes the reader wait here until release.
func (q *queue) hold() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.gate = len(q.waiting)
}

// release puts ms where hold was called, before all that came since.
func (q *queue) release(ms ...Message) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed || q.gate < 0 {
		return
	}
	q.waiting = slices.Insert(q.waiting, q.gate, ms...)
	for _, m := range ms {
		q.bytes += len(m.Data) + messageCost
	}
	q.gate = -1
	q.wake()
}

func (q *queue) close(why string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.shut(why)
}

func (q *queue) shut(why string) {
	if !q.closed {
		q.closed, q.why = true, why
		q.wake()
	}
}

func (q *queue) wake() {
	select {
	case q.news <- struct{}{}:
	default:
	}
}

// Next waits for the next message. If there is none, the queue was closed for the
// reason it returns, or ctx ended.
func (q *queue) Next(ctx context.Context) (m Message, ended string, ok bool) {
	for {
		q.mu.Lock()
		if len(q.waiting) > 0 && q.gate != 0 {
			m = q.waiting[0]
			q.waiting = q.waiting[1:]
			if m.picture {
				q.drawn -= len(m.Data) + messageCost
			} else {
				q.bytes -= len(m.Data) + messageCost
			}
			if q.gate > 0 {
				q.gate--
			}
			q.mu.Unlock()
			return m, "", true
		}
		closed, why := q.closed, q.why
		q.mu.Unlock()
		if closed {
			return Message{}, why, false
		}
		select {
		case <-q.news:
		case <-ctx.Done():
			return Message{}, "", false
		}
	}
}

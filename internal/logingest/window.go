package logingest

import (
	"sync"
	"time"
)

// Entry is one forwarded line as the REST API serves it.
type Entry struct {
	Time  time.Time `json:"time"`
	Level string    `json:"level"`
	// "agent" for the agent's own log, "plugin" for a plugin's.
	Source  string            `json:"source"`
	Plugin  string            `json:"plugin,omitempty"`
	Message string            `json:"message"`
	Attrs   map[string]string `json:"attrs,omitempty"`
	// size is what the entry counts against the window's byte bound.
	size int
}

func (e *Entry) bytes() int {
	n := len(e.Message) + len(e.Plugin) + len(e.Level) + len(e.Source) + 64
	for k, v := range e.Attrs {
		n += len(k) + len(v)
	}
	return n
}

// window is the recent lines of one host, bounded by count and bytes,
// oldest evicted first.
type window struct {
	mu       sync.Mutex
	maxLines int
	maxBytes int
	entries  []Entry
	bytes    int
}

func newWindow(maxLines, maxBytes int) *window {
	return &window{maxLines: maxLines, maxBytes: maxBytes}
}

func (w *window) add(e Entry) {
	e.size = e.bytes()
	w.mu.Lock()
	defer w.mu.Unlock()
	w.entries = append(w.entries, e)
	w.bytes += e.size
	for len(w.entries) > w.maxLines || (w.bytes > w.maxBytes && len(w.entries) > 1) {
		w.bytes -= w.entries[0].size
		w.entries[0] = Entry{}
		w.entries = w.entries[1:]
	}
}

// Query selects lines from a window.
type Query struct {
	// Limit is the most lines returned (the newest ones).
	Limit int
	// Plugin keeps only that plugin's lines.
	Plugin string
	// Source keeps only "agent" or "plugin" lines.
	Source string
}

// tail returns the newest lines matching q, oldest first.
func (w *window) tail(q Query) []Entry {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := make([]Entry, 0, min(q.Limit, len(w.entries)))
	for i := len(w.entries) - 1; i >= 0 && len(out) < q.Limit; i-- {
		if q.matches(&w.entries[i]) {
			out = append(out, w.entries[i])
		}
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

// counts returns how many lines each source has: a plugin by its ID, the
// agent itself as "".
func (w *window) counts() map[string]int {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := map[string]int{}
	for i := range w.entries {
		out[w.entries[i].Plugin]++
	}
	return out
}

func (q Query) matches(e *Entry) bool {
	return (q.Plugin == "" || e.Plugin == q.Plugin) && (q.Source == "" || e.Source == q.Source)
}

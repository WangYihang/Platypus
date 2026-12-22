package plugin

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

// Streaming directory listing (#413).
//
// host_fs_listdir_page in name order re-reads the whole directory for
// every page (see readDirPage), so walking an n-entry directory costs
// O(n²/limit). A plugin that only needs every entry once can ask for
// filesystem order instead:
//
//	{"path": "/proc", "order": "fs", "cursor": "<opaque>", "limit": N}
//
// The first request (no cursor) opens the directory and keeps the
// handle in the current plugin call's dirStreamTable. Each page is read
// straight from readdir, and next_cursor is a token naming that handle,
// so a full walk reads every entry once: O(n) time, O(limit) memory.
// The page carries "order": "fs" so the plugin can tell it got this
// mode; an agent without it ignores the request field and answers in
// name order with a name cursor, which a plugin that treats next_cursor
// as opaque handles the same way.
//
// Handles live only for the plugin call that opened them. The
// dispatcher wraps every wasm call in beginCall / end, and end closes
// whatever is still open however the call finished (return, error,
// timeout, stream end), so a handle never outlives its call. A cursor
// from another call, or from another plugin, is rejected as
// invalid_cursor. At most listdirMaxOpenStreams handles may be open in
// one call; a walker that stops early can release its handle with
// {"path": ..., "order": "fs", "cursor": "<token>", "close": true}.
//
// Entries added or removed while a directory is open may or may not be
// seen, as with readdir(3); every entry present for the whole walk is
// returned exactly once. Permission checks are those of the name-order
// mode: the path is allowlist-checked (symlinks resolved) when the
// handle is opened, and later pages must name the same path.
const (
	// listdirOrderFS is the request/response value of "order" for
	// filesystem-order streaming.
	listdirOrderFS = "fs"
	// listdirMaxOpenStreams caps the handles one plugin call may hold.
	listdirMaxOpenStreams = 64
	// streamCursorPrefix versions the stream token, as "v1:" does the
	// name cursor; the two can never be mistaken for each other.
	streamCursorPrefix = "s1:"
)

// dirStreamCallSeq numbers plugin calls process-wide, so a token minted
// in one call (of any plugin) never names a handle in another.
var dirStreamCallSeq atomic.Uint64

// dirStream is one open directory.
type dirStream struct {
	f    *os.File
	path string // the request path, as the plugin sent it
	// peek holds the entry read ahead to learn whether another page
	// follows; it is returned first on the next page.
	peek []fs.DirEntry
}

// dirStreamTable holds the open handles of the call in flight on one
// instance. An instance runs one call at a time (the pool hands each
// call its own), so there is at most one; the mutex only guards
// against a host function racing end().
type dirStreamTable struct {
	mu     sync.Mutex
	active bool
	callID uint64
	nextID uint64
	open   map[uint64]*dirStream
	// entriesRead counts entries pulled from readdir by this table,
	// for tests that check a walk is O(n).
	entriesRead uint64
}

// beginCall opens the per-call handle scope and returns the function
// that closes it. Nil-safe so dispatch paths need no guard.
func (pctx *pluginCtx) beginCall() func() {
	if pctx == nil {
		return func() {}
	}
	t := &pctx.dirStreams
	t.mu.Lock()
	t.closeAllLocked()
	t.active = true
	t.callID = dirStreamCallSeq.Add(1)
	t.mu.Unlock()
	return t.end
}

// end closes every handle the call left open and ends the scope.
func (t *dirStreamTable) end() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.closeAllLocked()
	t.active = false
}

func (t *dirStreamTable) closeAllLocked() {
	for id, s := range t.open {
		_ = s.f.Close()
		delete(t.open, id)
	}
}

func (t *dirStreamTable) closeLocked(id uint64) {
	if s, ok := t.open[id]; ok {
		_ = s.f.Close()
		delete(t.open, id)
	}
}

// openCount reports how many handles are open (tests).
func (t *dirStreamTable) openCount() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.open)
}

func (t *dirStreamTable) encodeCursor(id uint64) string {
	raw := streamCursorPrefix + strconv.FormatUint(t.callID, 10) + ":" + strconv.FormatUint(id, 10)
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

// decodeCursor returns the handle id a token names, or invalid_cursor
// when it is malformed or was minted by another call.
func (t *dirStreamTable) decodeCursor(cursor string) (uint64, error) {
	bad := errors.New("invalid_cursor")
	b, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil || !strings.HasPrefix(string(b), streamCursorPrefix) {
		return 0, bad
	}
	call, id, ok := strings.Cut(string(b[len(streamCursorPrefix):]), ":")
	if !ok {
		return 0, bad
	}
	callID, err1 := strconv.ParseUint(call, 10, 64)
	handle, err2 := strconv.ParseUint(id, 10, 64)
	if err1 != nil || err2 != nil {
		return 0, bad
	}
	if callID != t.callID {
		return 0, errors.New("invalid_cursor: from another plugin call")
	}
	return handle, nil
}

// streamPage serves one filesystem-order page. check is the allowlist
// check, run when a handle is opened. Outside a dispatched call (no
// scope to close handles in) it falls back to a name-order page.
func (pctx *pluginCtx) streamPage(req fsListdirPageRequest) (fsListdirPage, error) {
	t := &pctx.dirStreams
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.active {
		clean, err := pctx.checkFSReadPath(req.Path)
		if err != nil {
			return fsListdirPage{}, err
		}
		return listDirPage(clean, req.Cursor, req.Limit)
	}
	if req.Close {
		return t.releaseLocked(req)
	}
	id, s, err := t.streamForLocked(req, pctx.checkFSReadPath)
	if err != nil {
		return fsListdirPage{}, err
	}
	page, done, err := t.nextPageLocked(s, clampListdirLimit(req.Limit))
	if err != nil || done {
		t.closeLocked(id)
	}
	if err != nil {
		return fsListdirPage{}, fmt.Errorf("readdir: %w", err)
	}
	page.Order = listdirOrderFS
	if !done {
		page.NextCursor = t.encodeCursor(id)
	}
	return page, nil
}

// releaseLocked closes the handle a close request names. Closing a
// handle that is already gone (the walk reached the end) is not an
// error.
func (t *dirStreamTable) releaseLocked(req fsListdirPageRequest) (fsListdirPage, error) {
	if req.Cursor != "" {
		id, err := t.decodeCursor(req.Cursor)
		if err != nil {
			return fsListdirPage{}, err
		}
		if s, ok := t.open[id]; ok && s.path != req.Path {
			return fsListdirPage{}, errors.New("invalid_cursor: path mismatch")
		}
		t.closeLocked(id)
	}
	return fsListdirPage{Entries: []fsListEntry{}, Order: listdirOrderFS}, nil
}

// streamForLocked returns the handle a request continues, or opens a
// new one when it has no cursor.
func (t *dirStreamTable) streamForLocked(req fsListdirPageRequest, check func(string) (string, error)) (uint64, *dirStream, error) {
	if req.Cursor != "" {
		id, err := t.decodeCursor(req.Cursor)
		if err != nil {
			return 0, nil, err
		}
		s, ok := t.open[id]
		if !ok {
			return 0, nil, errors.New("invalid_cursor: listing closed")
		}
		if s.path != req.Path {
			return 0, nil, errors.New("invalid_cursor: path mismatch")
		}
		return id, s, nil
	}
	if len(t.open) >= listdirMaxOpenStreams {
		return 0, nil, fmt.Errorf("too_many_open_listings: max=%d per plugin call", listdirMaxOpenStreams)
	}
	clean, err := check(req.Path)
	if err != nil {
		return 0, nil, err
	}
	f, err := os.Open(clean)
	if err != nil {
		return 0, nil, fmt.Errorf("readdir: %w", err)
	}
	if t.open == nil {
		t.open = map[uint64]*dirStream{}
	}
	t.nextID++
	s := &dirStream{f: f, path: req.Path}
	t.open[t.nextID] = s
	return t.nextID, s, nil
}

// nextPageLocked reads up to limit entries from s, then one more to
// learn whether another page follows. done reports the end of the
// directory.
func (t *dirStreamTable) nextPageLocked(s *dirStream, limit int) (fsListdirPage, bool, error) {
	entries := s.peek
	s.peek = nil
	for len(entries) < limit {
		batch, err := s.f.ReadDir(min(limit-len(entries), listdirReadBatch))
		t.entriesRead += uint64(len(batch))
		entries = append(entries, batch...)
		if errors.Is(err, io.EOF) || (err == nil && len(batch) == 0) {
			return fsListdirPage{Entries: dirEntriesToList(s.f.Name(), entries)}, true, nil
		}
		if err != nil {
			return fsListdirPage{}, true, err
		}
	}
	peek, err := s.f.ReadDir(1)
	t.entriesRead += uint64(len(peek))
	if err != nil && !errors.Is(err, io.EOF) {
		return fsListdirPage{}, true, err
	}
	s.peek = peek
	return fsListdirPage{Entries: dirEntriesToList(s.f.Name(), entries)}, len(peek) == 0, nil
}

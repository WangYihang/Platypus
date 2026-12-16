package plugin

import (
	"container/list"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Browse snapshots (#414).
//
// The file browser pages a directory across separate requests and
// wants sorted pages, a total, page jumps and search over the whole
// directory. Any sorted view needs one full read of the directory, so
// instead of paying that O(n) on every page (name-order cursors) the
// agent reads the directory once and keeps a snapshot:
//
//	{"path": "/var/log", "order": "snapshot", "snapshot": "<id>",
//	 "offset": 200, "limit": 100, "sort": "size", "desc": true,
//	 "dirs_first": true, "hide_hidden": true, "filter": "log"}
//
// The first request (no snapshot id) reads the directory once, keeps
// only {name, type} per entry sorted by name, and answers with the
// snapshot id, the total and when it was taken. Every page is then a
// slice of the snapshot plus an lstat of just the entries on it: O(k).
// Offsets give page jumps; the filter (case-insensitive substring,
// plus hide_hidden for dot files) runs over the whole snapshot in
// memory. Sorting by size, mtime or mode needs an lstat of every entry,
// which is done once per snapshot and only when such a sort is asked
// for. The last sorted/filtered view is cached on the snapshot.
//
// Snapshots live in the agent process (browseSnapshots), not in the
// plugin's wasm memory, so only one page crosses the network per
// request. They are capped:
//   - entries per snapshot (browseMaxEntries): a bigger directory gets
//     no snapshot and the response says too_large; the caller then
//     pages it in filesystem order by offset ("fs_order": true), which
//     needs no snapshot but cannot sort, filter, count or jump;
//   - memory across all snapshots (browseMaxBytes, estimated), with
//     least-recently-used eviction;
//   - idle time (browseIdleTTL): a snapshot not read for that long is
//     dropped.
//
// An expired or evicted id is rebuilt transparently: the response
// carries the new id and taken_at. A snapshot is scoped to the plugin,
// the resolved path and the plugin's fs.read allowlist it was built
// under; an id presented with any other scope is treated as unknown
// and a fresh snapshot is built for the requested path, after the same
// allowlist check every listing gets.
const (
	// listdirOrderSnapshot is the request/response "order" of browse
	// snapshot pages. Agents without it ignore the field and answer in
	// name order, without "order", so a plugin can tell.
	listdirOrderSnapshot = "snapshot"

	browseMaxEntries = 1_000_000
	browseMaxBytes   = 64 << 20
	browseIdleTTL    = 90 * time.Second

	// browseEntryOverhead estimates the bytes one entry costs beyond
	// its name: string header plus the type word.
	browseEntryOverhead = 24
	// browseStatBytes is what the size/mtime/mode pass adds per entry.
	browseStatBytes = 24
	// browseViewBytes is what a cached sorted/filtered view adds per
	// matching entry.
	browseViewBytes = 4
)

// errBrowseTooLarge means the directory (or the stat pass a sort
// needs) does not fit the snapshot caps.
var errBrowseTooLarge = errors.New("too_large")

// browseSorts are the accepted "sort" values; "" means name.
var browseSorts = map[string]bool{"": true, "name": true, "size": true, "mtime": true, "mode": true, "type": true}

// fsSnapshotPage is envelope.Data for a snapshot-order request.
type fsSnapshotPage struct {
	Entries []fsListEntry `json:"entries"`
	Order   string        `json:"order"`
	// Snapshot names the snapshot the page came from; send it back to
	// read further pages of the same point-in-time view. Empty when
	// the directory was too large to snapshot.
	Snapshot string `json:"snapshot,omitempty"`
	// Total is the number of entries matching the filter; DirTotal is
	// the whole directory. Both 0 when TooLarge.
	Total    int `json:"total"`
	DirTotal int `json:"dir_total"`
	// Offset is where this page starts (clamped to Total).
	Offset          int   `json:"offset"`
	TakenAtUnixNano int64 `json:"taken_at_unix_nano,omitempty"`
	// TooLarge: no snapshot; the page is in filesystem order and only
	// HasMore says whether another follows.
	TooLarge bool `json:"too_large,omitempty"`
	HasMore  bool `json:"has_more"`
}

type browseLimits struct {
	maxEntries int
	maxBytes   int64
	idleTTL    time.Duration
}

type browseKey struct {
	plugin, path, scope string
}

type browseEntry struct {
	name string
	typ  fs.FileMode
}

type browseStat struct {
	size  int64
	mtime int64
	mode  uint32
}

type browseViewKey struct {
	sort       string
	desc       bool
	dirsFirst  bool
	hideHidden bool
	filter     string
}

// browseView is the cached sort/filter of a snapshot: idx lists the
// matching entries in display order; nil idx means all entries in
// name order.
type browseView struct {
	key      browseViewKey
	idx      []int32
	identity bool
}

func (v *browseView) len(s *browseSnapshot) int {
	if v.identity {
		return len(s.entries)
	}
	return len(v.idx)
}

func (v *browseView) at(i int) int {
	if v.identity {
		return i
	}
	return int(v.idx[i])
}

type browseSnapshot struct {
	id       string
	key      browseKey
	takenAt  time.Time
	lastUsed time.Time
	bytes    int64
	elem     *list.Element

	// mu guards the lazily built parts below.
	mu      sync.Mutex
	entries []browseEntry
	stats   []browseStat
	view    *browseView
}

// browseStore holds every snapshot of the agent process.
type browseStore struct {
	mu      sync.Mutex
	limits  browseLimits
	now     func() time.Time
	byID    map[string]*browseSnapshot
	lru     *list.List // front = most recently used
	bytes   int64
	janitor *time.Timer
	// builds counts directory reads, for tests.
	builds int
}

func newBrowseStore(l browseLimits) *browseStore {
	return &browseStore{limits: l, now: time.Now, byID: map[string]*browseSnapshot{}, lru: list.New()}
}

// browseSnapshots is the process-wide store every plugin shares; keys
// keep plugins and paths apart.
var browseSnapshots = newBrowseStore(browseLimits{
	maxEntries: browseMaxEntries,
	maxBytes:   browseMaxBytes,
	idleTTL:    browseIdleTTL,
})

func (pctx *pluginCtx) browseStore() *browseStore {
	if pctx.browse != nil {
		return pctx.browse
	}
	return browseSnapshots
}

// fsReadScope fingerprints the fs.read allowlist, so a snapshot built
// under one grant is not served under another.
func (pctx *pluginCtx) fsReadScope() string {
	return strings.Join(pctx.manifest.Capabilities.FSRead.Paths, "\x00")
}

// snapshotPage serves one snapshot-order request.
func (pctx *pluginCtx) snapshotPage(req fsListdirPageRequest) (fsSnapshotPage, error) {
	clean, err := pctx.checkFSReadPath(req.Path)
	if err != nil {
		return fsSnapshotPage{}, err
	}
	if !browseSorts[req.Sort] {
		return fsSnapshotPage{}, fmt.Errorf("invalid_sort: %q", req.Sort)
	}
	limit := clampListdirLimit(req.Limit)
	offset := max(req.Offset, 0)
	if req.FSOrder {
		return fsOffsetPage(clean, offset, limit)
	}
	store := pctx.browseStore()
	snap, err := store.acquire(browseKey{plugin: pctx.id, path: clean, scope: pctx.fsReadScope()}, req.Snapshot)
	if errors.Is(err, errBrowseTooLarge) {
		return fsOffsetPage(clean, offset, limit)
	}
	if err != nil {
		return fsSnapshotPage{}, err
	}
	return store.page(snap, clean, req, offset, limit)
}

// fsOffsetPage is the fallback for directories too large to snapshot:
// limit entries in filesystem order starting offset entries in. Each
// page re-reads the directory up to its end, O(offset + limit), and
// assumes readdir order is stable while the directory is unchanged.
func fsOffsetPage(dir string, offset, limit int) (fsSnapshotPage, error) {
	f, err := os.Open(dir)
	if err != nil {
		return fsSnapshotPage{}, fmt.Errorf("readdir: %w", err)
	}
	defer f.Close()
	if err := skipDirEntries(f, offset); err != nil {
		return fsSnapshotPage{}, err
	}
	entries, more, err := readDirEntries(f, limit)
	if err != nil {
		return fsSnapshotPage{}, err
	}
	return fsSnapshotPage{
		Entries:  dirEntriesToList(entries),
		Order:    listdirOrderSnapshot,
		Offset:   offset,
		TooLarge: true,
		HasMore:  more,
	}, nil
}

// skipDirEntries reads and drops n entries.
func skipDirEntries(f *os.File, n int) error {
	for n > 0 {
		batch, err := f.ReadDir(min(n, listdirReadBatch))
		n -= len(batch)
		if errors.Is(err, io.EOF) || (err == nil && len(batch) == 0) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("readdir: %w", err)
		}
	}
	return nil
}

// readDirEntries reads up to limit entries, then one more to learn
// whether more follow.
func readDirEntries(f *os.File, limit int) ([]fs.DirEntry, bool, error) {
	var out []fs.DirEntry
	for len(out) <= limit {
		batch, err := f.ReadDir(min(limit+1-len(out), listdirReadBatch))
		out = append(out, batch...)
		if errors.Is(err, io.EOF) || (err == nil && len(batch) == 0) {
			break
		}
		if err != nil {
			return nil, false, fmt.Errorf("readdir: %w", err)
		}
	}
	if len(out) > limit {
		return out[:limit], true, nil
	}
	return out, false, nil
}

// acquire returns the snapshot id names when it is still held for
// key, or builds a new one.
func (s *browseStore) acquire(key browseKey, id string) (*browseSnapshot, error) {
	s.mu.Lock()
	s.sweepLocked()
	if snap := s.byID[id]; snap != nil && snap.key == key {
		snap.lastUsed = s.now()
		s.lru.MoveToFront(snap.elem)
		s.mu.Unlock()
		return snap, nil
	}
	s.builds++
	s.mu.Unlock()

	entries, bytes, err := readBrowseEntries(key.path, s.limits)
	if err != nil {
		return nil, err
	}
	sort.Slice(entries, func(i, j int) bool { return naturalCompare(entries[i].name, entries[j].name) < 0 })
	snap := &browseSnapshot{id: newBrowseID(), key: key, entries: entries, bytes: bytes}

	s.mu.Lock()
	defer s.mu.Unlock()
	snap.takenAt = s.now()
	snap.lastUsed = snap.takenAt
	s.dropKeyLocked(key)
	s.insertLocked(snap)
	return snap, nil
}

// readBrowseEntries reads dir once, keeping {name, type}. It stops with
// errBrowseTooLarge as soon as the directory passes a cap.
func readBrowseEntries(dir string, l browseLimits) ([]browseEntry, int64, error) {
	f, err := os.Open(dir)
	if err != nil {
		return nil, 0, fmt.Errorf("readdir: %w", err)
	}
	defer f.Close()
	var out []browseEntry
	var bytes int64
	for {
		batch, err := f.ReadDir(listdirReadBatch)
		for _, e := range batch {
			out = append(out, browseEntry{name: e.Name(), typ: e.Type()})
			bytes += int64(len(e.Name())) + browseEntryOverhead
		}
		if len(out) > l.maxEntries || bytes > l.maxBytes {
			return nil, 0, errBrowseTooLarge
		}
		if errors.Is(err, io.EOF) || (err == nil && len(batch) == 0) {
			return out, bytes, nil
		}
		if err != nil {
			return nil, 0, fmt.Errorf("readdir: %w", err)
		}
	}
}

func newBrowseID() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return "b1." + base64.RawURLEncoding.EncodeToString(b[:])
}

// sweepLocked drops snapshots idle past the TTL.
func (s *browseStore) sweepLocked() {
	cutoff := s.now().Add(-s.limits.idleTTL)
	for e := s.lru.Back(); e != nil; {
		snap := e.Value.(*browseSnapshot)
		prev := e.Prev()
		if !snap.lastUsed.Before(cutoff) {
			return
		}
		s.removeLocked(snap)
		e = prev
	}
}

// dropKeyLocked drops older snapshots of key: a request without an id
// asks for a fresh view (first visit or Refresh).
func (s *browseStore) dropKeyLocked(key browseKey) {
	for e := s.lru.Front(); e != nil; {
		next := e.Next()
		if snap := e.Value.(*browseSnapshot); snap.key == key {
			s.removeLocked(snap)
		}
		e = next
	}
}

func (s *browseStore) removeLocked(snap *browseSnapshot) {
	if snap.elem == nil {
		return
	}
	s.lru.Remove(snap.elem)
	snap.elem = nil
	delete(s.byID, snap.id)
	s.bytes -= snap.bytes
}

// insertLocked adds snap, evicting least-recently-used snapshots until
// the memory cap holds.
func (s *browseStore) insertLocked(snap *browseSnapshot) {
	s.evictLocked(snap.bytes, nil)
	snap.elem = s.lru.PushFront(snap)
	s.byID[snap.id] = snap
	s.bytes += snap.bytes
	s.scheduleJanitorLocked()
}

// evictLocked frees room for need more bytes, never evicting keep.
func (s *browseStore) evictLocked(need int64, keep *browseSnapshot) {
	for e := s.lru.Back(); e != nil && s.bytes+need > s.limits.maxBytes; {
		prev := e.Prev()
		if snap := e.Value.(*browseSnapshot); snap != keep {
			s.removeLocked(snap)
		}
		e = prev
	}
}

// grow accounts delta more bytes to snap (a stat pass or a view),
// evicting others to make room; errBrowseTooLarge when snap alone
// would pass the cap.
func (s *browseStore) grow(snap *browseSnapshot, delta int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if snap.bytes+delta > s.limits.maxBytes {
		return errBrowseTooLarge
	}
	snap.bytes += delta
	if snap.elem == nil {
		return nil // evicted meanwhile: still usable for this page, not held
	}
	s.bytes += delta
	s.evictLocked(0, snap)
	return nil
}

// scheduleJanitorLocked arms a timer that drops idle snapshots even
// when no further request comes, so their memory is returned.
func (s *browseStore) scheduleJanitorLocked() {
	if s.janitor != nil {
		return
	}
	s.janitor = time.AfterFunc(s.limits.idleTTL, s.janitorTick)
}

func (s *browseStore) janitorTick() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweepLocked()
	if s.lru.Len() == 0 {
		s.janitor = nil
		return
	}
	s.janitor.Reset(s.limits.idleTTL)
}

// len reports how many snapshots are held (tests).
func (s *browseStore) len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lru.Len()
}

// page builds one page of snap.
func (s *browseStore) page(snap *browseSnapshot, dir string, req fsListdirPageRequest, offset, limit int) (fsSnapshotPage, error) {
	snap.mu.Lock()
	defer snap.mu.Unlock()
	vk := browseViewKey{sort: req.Sort, desc: req.Desc, dirsFirst: req.DirsFirst, hideHidden: req.HideHidden, filter: req.Filter}
	view, err := s.viewFor(snap, dir, vk)
	if err != nil {
		return fsSnapshotPage{}, err
	}
	total := view.len(snap)
	offset = min(offset, total)
	end := min(offset+limit, total)
	entries := make([]fsListEntry, 0, end-offset)
	for i := offset; i < end; i++ {
		if e, ok := lstatBrowseEntry(dir, snap.entries[view.at(i)]); ok {
			entries = append(entries, e)
		}
	}
	return fsSnapshotPage{
		Entries:         entries,
		Order:           listdirOrderSnapshot,
		Snapshot:        snap.id,
		Total:           total,
		DirTotal:        len(snap.entries),
		Offset:          offset,
		TakenAtUnixNano: snap.takenAt.UnixNano(),
		HasMore:         end < total,
	}, nil
}

// lstatBrowseEntry is the wire shape of one snapshot entry, lstat()ed
// now. An entry removed since the snapshot was taken is skipped.
func lstatBrowseEntry(dir string, e browseEntry) (fsListEntry, bool) {
	info, err := os.Lstat(filepath.Join(dir, e.name))
	if err != nil {
		return fsListEntry{}, false
	}
	return fsListEntry{
		Name:    e.name,
		IsDir:   info.IsDir(),
		Size:    info.Size(),
		ModTime: info.ModTime().Unix(),
		Mode:    posixMode(info.Mode()),
	}, true
}

// viewFor returns snap's view for vk, building (and caching) it when
// it is not the cached one. Callers hold snap.mu.
func (s *browseStore) viewFor(snap *browseSnapshot, dir string, vk browseViewKey) (*browseView, error) {
	if snap.view != nil && snap.view.key == vk {
		return snap.view, nil
	}
	if vk == (browseViewKey{}) || vk == (browseViewKey{sort: "name"}) {
		return s.cacheView(snap, &browseView{key: vk, identity: true})
	}
	if browseSortNeedsStat(vk.sort) {
		if err := s.statAll(snap, dir); err != nil {
			return nil, err
		}
	}
	idx := filterBrowseEntries(snap.entries, vk)
	sortBrowseView(snap, idx, vk)
	return s.cacheView(snap, &browseView{key: vk, idx: idx})
}

// cacheView keeps v as snap's cached view, accounting its memory.
func (s *browseStore) cacheView(snap *browseSnapshot, v *browseView) (*browseView, error) {
	var old int64
	if snap.view != nil {
		old = int64(len(snap.view.idx)) * browseViewBytes
	}
	if err := s.grow(snap, int64(len(v.idx))*browseViewBytes-old); err != nil {
		return nil, err
	}
	snap.view = v
	return v, nil
}

func browseSortNeedsStat(sort string) bool {
	return sort == "size" || sort == "mtime" || sort == "mode"
}

// statAll lstat()s every entry once per snapshot, for the size, mtime
// and mode sorts. Entries that vanished sort as zero.
func (s *browseStore) statAll(snap *browseSnapshot, dir string) error {
	if snap.stats != nil {
		return nil
	}
	if err := s.grow(snap, int64(len(snap.entries))*browseStatBytes); err != nil {
		return err
	}
	stats := make([]browseStat, len(snap.entries))
	for i, e := range snap.entries {
		info, err := os.Lstat(filepath.Join(dir, e.name))
		if err != nil {
			continue
		}
		stats[i] = browseStat{size: info.Size(), mtime: info.ModTime().UnixNano(), mode: posixMode(info.Mode())}
	}
	snap.stats = stats
	return nil
}

// filterBrowseEntries returns the indexes (in name order) of entries
// that pass vk's filter and hidden-file rule.
func filterBrowseEntries(entries []browseEntry, vk browseViewKey) []int32 {
	needle := strings.ToLower(vk.filter)
	idx := make([]int32, 0, len(entries))
	for i, e := range entries {
		if vk.hideHidden && strings.HasPrefix(e.name, ".") {
			continue
		}
		if needle != "" && !containsFold(e.name, needle) {
			continue
		}
		idx = append(idx, int32(i))
	}
	return idx
}

// containsFold reports whether name contains lowerNeedle, ignoring
// case. Lower-case ASCII names (most of them) skip the allocation.
func containsFold(name, lowerNeedle string) bool {
	for i := 0; i < len(name); i++ {
		if c := name[i]; c >= 0x80 || ('A' <= c && c <= 'Z') {
			return strings.Contains(strings.ToLower(name), lowerNeedle)
		}
	}
	return strings.Contains(name, lowerNeedle)
}

// sortBrowseView orders idx for vk. idx starts in name order, so a tie
// on the sort key falls back to the index, i.e. to name order; desc
// reverses the whole comparison, while dirs_first stays on top, as in
// the file browser's client-side sort.
func sortBrowseView(snap *browseSnapshot, idx []int32, vk browseViewKey) {
	primary := browseComparator(snap, vk.sort)
	sort.Slice(idx, func(x, y int) bool {
		a, b := int(idx[x]), int(idx[y])
		if vk.dirsFirst && vk.sort != "type" {
			if ra, rb := browseTypeRank(snap.entries[a]), browseTypeRank(snap.entries[b]); ra != rb {
				return ra < rb
			}
		}
		c := primary(a, b)
		if c == 0 {
			c = cmpInt(a, b)
		}
		if vk.desc {
			return c > 0
		}
		return c < 0
	})
}

// browseComparator compares two entries by the sort key. Name order is
// the index order, so "name" compares indexes.
func browseComparator(snap *browseSnapshot, key string) func(a, b int) int {
	switch key {
	case "size":
		return func(a, b int) int { return cmpInt64(snap.stats[a].size, snap.stats[b].size) }
	case "mtime":
		return func(a, b int) int { return cmpInt64(snap.stats[a].mtime, snap.stats[b].mtime) }
	case "mode":
		return func(a, b int) int { return cmpInt64(int64(snap.stats[a].mode), int64(snap.stats[b].mode)) }
	case "type":
		return func(a, b int) int { return compareBrowseType(snap.entries[a], snap.entries[b]) }
	default:
		return func(a, b int) int { return cmpInt(a, b) }
	}
}

// browseTypeRank puts directories first, then symlinks, then files.
func browseTypeRank(e browseEntry) int {
	switch {
	case e.typ.IsDir():
		return 0
	case e.typ&fs.ModeSymlink != 0:
		return 1
	default:
		return 2
	}
}

// compareBrowseType groups by type rank, then files by extension.
func compareBrowseType(a, b browseEntry) int {
	ra, rb := browseTypeRank(a), browseTypeRank(b)
	if ra != rb {
		return cmpInt(ra, rb)
	}
	if ra != 2 {
		return 0
	}
	return naturalCompare(extKey(a.name), extKey(b.name))
}

// extKey is a file name's lower-case extension, "" for dot files and
// names without one.
func extKey(name string) string {
	i := strings.LastIndexByte(name, '.')
	if i <= 0 || i == len(name)-1 {
		return ""
	}
	return strings.ToLower(name[i+1:])
}

func cmpInt(a, b int) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

func cmpInt64(a, b int64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// naturalCompare orders names the way the file browser does: ASCII
// case-insensitive, with runs of digits compared as numbers ("f2"
// before "f10"). Names equal under that rule fall back to byte order,
// so the result is a total order.
func naturalCompare(a, b string) int {
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		if isDigit(a[i]) && isDigit(b[j]) {
			c, ni, nj := compareDigitRuns(a, b, i, j)
			if c != 0 {
				return c
			}
			i, j = ni, nj
			continue
		}
		if c := cmpInt(int(lowerASCII(a[i])), int(lowerASCII(b[j]))); c != 0 {
			return c
		}
		i++
		j++
	}
	if c := cmpInt(len(a)-i, len(b)-j); c != 0 {
		return c
	}
	return strings.Compare(a, b)
}

// compareDigitRuns compares the digit runs starting at a[i] and b[j]
// by value and returns where each run ends.
func compareDigitRuns(a, b string, i, j int) (int, int, int) {
	ei, ej := digitRunEnd(a, i), digitRunEnd(b, j)
	da := strings.TrimLeft(a[i:ei], "0")
	db := strings.TrimLeft(b[j:ej], "0")
	if c := cmpInt(len(da), len(db)); c != 0 {
		return c, ei, ej
	}
	return strings.Compare(da, db), ei, ej
}

func digitRunEnd(s string, i int) int {
	for i < len(s) && isDigit(s[i]) {
		i++
	}
	return i
}

func isDigit(c byte) bool { return '0' <= c && c <= '9' }

func lowerASCII(c byte) byte {
	if 'A' <= c && c <= 'Z' {
		return c + 'a' - 'A'
	}
	return c
}

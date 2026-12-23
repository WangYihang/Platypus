package plugin

import (
	"container/heap"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	extism "github.com/extism/go-sdk"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

// host_fs_read / host_fs_listdir(_page) / host_fs_stat / host_fs_readlink
// give plugins read-only filesystem access bounded to
// manifest.capabilities.fs.read.paths.
// Symlinks are resolved before the allowlist check so a symlink under
// an allowed dir pointing somewhere unallowed (e.g. /etc/nginx/foo ->
// /etc/shadow) is rejected. host_fs_readlink is the exception: it reads
// the link itself, so its last component is checked unresolved (see
// checkFSReadlinkPath).
//
// Capability gate: CapFSRead (plus per-path manifest spec).

// posixMode converts an os.FileMode into the POSIX mode bits the
// kernel exposes via stat(2): the low 9 bits are rwx perms, plus
// SUID (0o4000), SGID (0o2000), and sticky (0o1000). Go encodes
// those three bits in non-POSIX positions (ModeSetuid<<23, etc.),
// so we have to translate. Used by listdir + stat so plugins that
// inspect special bits — sys-security's fs.suid_outliers — get the
// shape they expect.
func posixMode(m os.FileMode) uint32 {
	out := uint32(m.Perm())
	if m&os.ModeSetuid != 0 {
		out |= 0o4000
	}
	if m&os.ModeSetgid != 0 {
		out |= 0o2000
	}
	if m&os.ModeSticky != 0 {
		out |= 0o1000
	}
	return out
}

// fsListEntry is the on-the-wire shape returned by host_fs_listdir
// (one per entry) and host_fs_stat (single).
type fsListEntry struct {
	Name    string `json:"name"`
	IsDir   bool   `json:"is_dir"`
	Size    int64  `json:"size"`
	ModTime int64  `json:"mtime_unix"`
	// Mode carries the POSIX mode bits the kernel exposes via stat:
	// the low 9 are the rwx perms; the next 3 are SUID (0o4000),
	// SGID (0o2000), sticky (0o1000). Added originally for the
	// archive walker (sys-file-archive) so tar headers can
	// round-trip executability + readability when an operator
	// downloads a tree. The SUID / SGID / sticky bits were folded in
	// later for sys-security's fs.suid_outliers check; existing
	// plugins that mask with `& 0o777` keep working. Always sent, so
	// that a missing mode means "unknown" and never 0; agents before
	// #566 left 0 out.
	Mode uint32 `json:"mode"`
	// IsLink marks a symbolic link; Mode and Size are then the link's
	// own. Absent from agents before #566, which list a link like a
	// file. LinkTarget is what readlink(2) returns, empty when that
	// fails.
	IsLink     bool   `json:"is_link"`
	LinkTarget string `json:"link_target,omitempty"`
	// UID / GID are the owner's numeric ids from lstat, on unix only
	// (plugincompat.FeatureFSStatOwner). Absent on Windows and from
	// older agents, so a plugin tells "unknown" from root (0).
	UID *uint32 `json:"uid,omitempty"`
	GID *uint32 `json:"gid,omitempty"`
}

// newFSListEntry is the wire shape of an entry from its lstat info.
// readlink reads the entry when it is a link.
func newFSListEntry(info fs.FileInfo, readlink func() (string, error)) fsListEntry {
	e := fsListEntry{
		Name:    info.Name(),
		IsDir:   info.IsDir(),
		Size:    info.Size(),
		ModTime: info.ModTime().Unix(),
		Mode:    posixMode(info.Mode()),
		IsLink:  info.Mode()&fs.ModeSymlink != 0,
	}
	if e.IsLink {
		e.LinkTarget, _ = readlink()
	}
	if uid, gid, ok := fileOwner(info); ok {
		e.UID, e.GID = &uid, &gid
	}
	return e
}

func (pctx *pluginCtx) hostFSRead(_ context.Context, p *extism.CurrentPlugin, stack []uint64) {
	if !pctx.granted[pluginbundle.CapFSRead] {
		returnEnvelope(p, stack, denied("fs.read"))
		return
	}
	path, err := readStringArg(p, stack[0])
	if err != nil {
		returnEnvelope(p, stack, failed("read_path: "+err.Error()))
		return
	}
	f, err := pctx.openFSRead(path)
	if err != nil {
		returnEnvelope(p, stack, failed(err.Error()))
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		returnEnvelope(p, stack, failed("stat: "+err.Error()))
		return
	}
	if st.IsDir() {
		returnEnvelope(p, stack, failed("is_directory"))
		return
	}
	if st.Size() > pctx.maxFileReadSize {
		returnEnvelope(p, stack, failed(fmt.Sprintf(
			"file_too_large: size=%d max=%d", st.Size(), pctx.maxFileReadSize)))
		return
	}
	// io.ReadAll bounded by maxFileReadSize+1 — a Stat()-reported
	// size is meaningless for /proc and /sys virtual files (they
	// report size=0 but stream real content on read). Capping at
	// maxFileReadSize+1 lets the per-plugin limit still bite for
	// genuinely large files while letting /proc/meminfo etc. flow
	// through. Allocates only what's read; no upfront pre-allocation
	// hurts reading large real files but the write-then-cap shape is
	// far less subtle than "trust st.Size()".
	limited := io.LimitReader(f, pctx.maxFileReadSize+1)
	data, err := io.ReadAll(limited)
	if err != nil {
		returnEnvelope(p, stack, failed("read: "+err.Error()))
		return
	}
	if int64(len(data)) > pctx.maxFileReadSize {
		returnEnvelope(p, stack, failed(fmt.Sprintf(
			"file_too_large: read>%d", pctx.maxFileReadSize)))
		return
	}
	returnEnvelope(p, stack, envelope{Ok: true, Data: rawJSONString(string(data))})
}

// fsReadRangeRequest is the JSON the wasm passes when it wants a
// specific byte slice of a file rather than the whole thing. Used by
// streaming-style plugins (e.g. sys-file-read) that chunk a large
// file into wire-sized frames; the existing host_fs_read returns
// the whole file (capped by maxFileReadSize), which doesn't scale.
type fsReadRangeRequest struct {
	Path   string `json:"path"`
	Offset int64  `json:"offset"`
	// Length is the max bytes to return. 0 = "all remaining bytes
	// from offset", clamped at maxFileReadRangeBytes per call so a
	// single call can't blow the wasm memory limit.
	Length int64 `json:"length"`
}

// fsReadRangeResponse is the structured envelope.Data the wasm
// receives. EOF is true when offset+returned bytes covered the
// trailing tail of the file (no more bytes available).
type fsReadRangeResponse struct {
	Data []byte `json:"data"`
	EOF  bool   `json:"eof"`
	Size int64  `json:"size"`
	Mode uint32 `json:"mode"`
}

// maxFileReadRangeBytes caps a single host_fs_read_range call so a
// wasm asking for "Length=10 GiB" still returns sanely. Tuned to
// stay well under internal/link.FrameMaxBytes (1 MiB) so the
// returned bytes can be wrapped in a single wire frame on the
// downstream legacy bridge path.
const maxFileReadRangeBytes = 256 * 1024

// hostFSReadRange reads a specific byte slice of a regular file.
// Stateless on the host side: opens, seeks, reads, closes per call.
// Per-chunk overhead is a few syscalls — fine for the sequential
// streaming pattern this fn is intended for, where each chunk is
// 64-256 KiB. A handle-based API would amortise the syscalls but
// requires per-plugin state lifecycle that's not worth the
// complexity for the (rare-in-practice) high-throughput case.
func (pctx *pluginCtx) hostFSReadRange(_ context.Context, p *extism.CurrentPlugin, stack []uint64) {
	if !pctx.granted[pluginbundle.CapFSRead] {
		returnEnvelope(p, stack, denied("fs.read"))
		return
	}
	raw, err := readStringArg(p, stack[0])
	if err != nil {
		returnEnvelope(p, stack, failed("read_arg: "+err.Error()))
		return
	}
	var req fsReadRangeRequest
	if err := json.Unmarshal([]byte(raw), &req); err != nil {
		returnEnvelope(p, stack, failed("parse_request: "+err.Error()))
		return
	}
	f, err := pctx.openFSRead(req.Path)
	if err != nil {
		returnEnvelope(p, stack, failed(err.Error()))
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		returnEnvelope(p, stack, failed("stat: "+err.Error()))
		return
	}
	if st.IsDir() {
		returnEnvelope(p, stack, failed("is_directory"))
		return
	}
	want := req.Length
	if want <= 0 || want > maxFileReadRangeBytes {
		want = maxFileReadRangeBytes
	}
	if req.Offset > 0 {
		if _, err := f.Seek(req.Offset, io.SeekStart); err != nil {
			returnEnvelope(p, stack, failed("seek: "+err.Error()))
			return
		}
	}
	buf := make([]byte, want)
	n, err := io.ReadFull(f, buf)
	// io.ReadFull returns ErrUnexpectedEOF when it reads at least
	// one byte but fewer than len(buf) — that's our signal that we
	// hit the file's tail. EOF (zero bytes read) is the same signal
	// when offset already pointed past the end. Either way the
	// caller should know "no more after this batch".
	eof := false
	switch err {
	case nil:
		// Buffer fully filled — there may be more data after.
	case io.EOF, io.ErrUnexpectedEOF:
		eof = true
	default:
		returnEnvelope(p, stack, failed("read: "+err.Error()))
		return
	}
	resp := fsReadRangeResponse{
		Data: buf[:n],
		EOF:  eof,
		Size: st.Size(),
		Mode: posixMode(st.Mode()),
	}
	returnEnvelope(p, stack, okData(resp))
}

// Directory listings are paginated so a plugin's memory use is set by
// the page it asks for, not by how many entries happen to be on disk.
//
// host_fs_listdir_page takes a JSON request
//
//	{"path": "/abs/dir", "cursor": "<opaque>", "limit": N}
//
// and returns, inside the usual envelope,
//
//	{"entries": [fsListEntry...], "next_cursor": "<opaque>"}
//
// Pages follow byte-wise sorted name order. The cursor encodes the
// name of the last entry selected for the page, and the next page holds
// the entries whose names sort strictly after it. Because a cursor
// names a position in the order rather than an offset, it stays valid
// when entries are added or removed between calls: a removed entry is
// simply absent, an added one shows up on a later page if it sorts
// after the cursor, and nothing already returned is returned again.
// next_cursor is empty on the last page.
//
// With "order": "fs" the request instead streams the directory in
// filesystem order for the rest of the plugin call; see
// host_fs_listdir_stream.go. With "order": "snapshot" it pages a
// point-in-time snapshot kept across calls, by offset, sorted and
// filtered on request; see host_fs_listdir_snapshot.go.
//
// host_fs_listdir (plain path in, bare JSON array out) is kept for
// plugins built before pagination existed. It returns the first page
// at the hard maximum size, with no error and no cursor: a directory
// larger than that is truncated rather than failing, and callers that
// need the rest must move to host_fs_listdir_page.
const (
	// listdirDefaultLimit is the page size when the request's limit is
	// zero or negative.
	listdirDefaultLimit = 1_000
	// listdirMaxLimit is the largest page the host will build; larger
	// limits are clamped. Matches the old single-response cap, which
	// bounded the JSON a plugin had to decode to ~1 MiB.
	listdirMaxLimit = 10_000
	// listdirReadBatch is how many entries are pulled from the kernel
	// per ReadDir call while scanning for a page.
	listdirReadBatch = 512
)

// fsListdirPageRequest is the JSON argument of host_fs_listdir_page.
type fsListdirPageRequest struct {
	Path   string `json:"path"`
	Cursor string `json:"cursor,omitempty"`
	Limit  int    `json:"limit,omitempty"`
	// Order "fs" asks for a filesystem-order stream; anything else
	// (including absent) means name order. See host_fs_listdir_stream.go.
	Order string `json:"order,omitempty"`
	// Close, with Order "fs" and a stream cursor, releases that stream.
	Close bool `json:"close,omitempty"`

	// Browse-snapshot fields, used with Order "snapshot" (#414); see
	// host_fs_listdir_snapshot.go.
	Snapshot   string `json:"snapshot,omitempty"`
	Offset     int    `json:"offset,omitempty"`
	Sort       string `json:"sort,omitempty"`
	Desc       bool   `json:"desc,omitempty"`
	DirsFirst  bool   `json:"dirs_first,omitempty"`
	HideHidden bool   `json:"hide_hidden,omitempty"`
	Filter     string `json:"filter,omitempty"`
	// FSOrder pages a directory too large to snapshot in filesystem
	// order by offset.
	FSOrder bool `json:"fs_order,omitempty"`
}

// fsListdirPage is envelope.Data for host_fs_listdir_page.
type fsListdirPage struct {
	Entries    []fsListEntry `json:"entries"`
	NextCursor string        `json:"next_cursor"`
	// Order is "fs" on filesystem-order pages and absent on name-order
	// ones, so a plugin can tell which it got.
	Order string `json:"order,omitempty"`
}

// clampListdirLimit applies the default and hard maximum page sizes.
func clampListdirLimit(limit int) int {
	if limit <= 0 {
		return listdirDefaultLimit
	}
	if limit > listdirMaxLimit {
		return listdirMaxLimit
	}
	return limit
}

// encodeListdirCursor / decodeListdirCursor turn the last name of a
// page into an opaque token and back. The "v1:" prefix leaves room to
// change the encoding without misreading an old cursor.
func encodeListdirCursor(lastName string) string {
	return base64.RawURLEncoding.EncodeToString([]byte("v1:" + lastName))
}

func decodeListdirCursor(cursor string) (string, error) {
	if cursor == "" {
		return "", nil
	}
	b, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil || !strings.HasPrefix(string(b), "v1:") || len(b) == len("v1:") {
		return "", errors.New("invalid_cursor")
	}
	return string(b[len("v1:"):]), nil
}

// dirEntryMaxHeap keeps the smallest names seen so far: the root is the
// largest kept name, so it is the one evicted when the heap is full.
type dirEntryMaxHeap []fs.DirEntry

func (h dirEntryMaxHeap) Len() int           { return len(h) }
func (h dirEntryMaxHeap) Less(i, j int) bool { return h[i].Name() > h[j].Name() }
func (h dirEntryMaxHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *dirEntryMaxHeap) Push(x any)        { *h = append(*h, x.(fs.DirEntry)) }
func (h *dirEntryMaxHeap) Pop() any {
	old := *h
	n := len(old)
	x := old[n-1]
	old[n-1] = nil
	*h = old[:n-1]
	return x
}

// readDirPage returns the first limit entries of d, just opened, in sorted name
// order, whose names sort strictly after `after` ("" = from the start),
// and whether more such entries exist.
//
// Memory trade-off: directory order on disk is arbitrary, so finding
// the next page in sorted order needs a look at every entry. Rather
// than sort the whole directory, this streams it in ReadDir batches of
// listdirReadBatch and keeps only the limit+1 smallest qualifying
// entries in a bounded max-heap. Peak memory is therefore one read
// batch plus limit+1 entries regardless of directory size; the extra
// entry tells us whether another page follows. The cost moves to time:
// every page re-reads the whole directory, O(n log limit) per page and
// O(n²/limit · log limit) to walk all of it. For a 289k-entry directory
// at the default 1,000 page size that is ~290 full scans, which is the
// price of bounded memory plus stateless, add/delete-tolerant cursors.
// Plugins are expected to stop paging once their own caps are reached,
// so most never walk a huge directory to the end.
func readDirPage(d *fsDir, after string, limit int) ([]fs.DirEntry, bool, error) {
	keep := limit + 1
	h := make(dirEntryMaxHeap, 0, keep)
	for {
		batch, err := d.f.ReadDir(listdirReadBatch)
		for _, e := range batch {
			name := e.Name()
			if after != "" && name <= after {
				continue
			}
			if h.Len() < keep {
				heap.Push(&h, e)
				continue
			}
			if name < h[0].Name() {
				h[0] = e
				heap.Fix(&h, 0)
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return nil, false, err
		}
		if len(batch) == 0 {
			break
		}
	}
	entries := []fs.DirEntry(h)
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	more := len(entries) > limit
	if more {
		entries = entries[:limit]
	}
	return entries, more, nil
}

// listDirPage builds one host_fs_listdir_page response for a directory
// just opened by openFSDir. Entries that vanish between readdir and
// lstat are skipped; the cursor still advances past them because it is
// taken from the selected names, not from the returned ones.
func listDirPage(d *fsDir, cursor string, limit int) (fsListdirPage, error) {
	after, err := decodeListdirCursor(cursor)
	if err != nil {
		return fsListdirPage{}, err
	}
	limit = clampListdirLimit(limit)
	entries, more, err := readDirPage(d, after, limit)
	if err != nil {
		return fsListdirPage{}, fmt.Errorf("readdir: %w", err)
	}
	page := fsListdirPage{Entries: d.list(entries)}
	if more {
		page.NextCursor = encodeListdirCursor(entries[len(entries)-1].Name())
	}
	return page, nil
}

// listEntry is the wire shape of the entry of d that info describes.
func (d *fsDir) listEntry(info fs.FileInfo) fsListEntry {
	return newFSListEntry(info, func() (string, error) { return d.readlink(info.Name()) })
}

// list lstat()s each entry of d into its wire shape. Entries that
// vanish between readdir and lstat are skipped.
func (d *fsDir) list(entries []fs.DirEntry) []fsListEntry {
	out := make([]fsListEntry, 0, len(entries))
	for _, e := range entries {
		info, err := d.entryInfo(e)
		if err != nil {
			continue
		}
		out = append(out, d.listEntry(info))
	}
	return out
}

// hostFSListdirPage implements host_fs_listdir_page; see the comment
// above listdirDefaultLimit for the request and response shapes.
func (pctx *pluginCtx) hostFSListdirPage(_ context.Context, p *extism.CurrentPlugin, stack []uint64) {
	if !pctx.granted[pluginbundle.CapFSRead] {
		returnEnvelope(p, stack, denied("fs.read"))
		return
	}
	raw, err := readStringArg(p, stack[0])
	if err != nil {
		returnEnvelope(p, stack, failed("read_arg: "+err.Error()))
		return
	}
	var req fsListdirPageRequest
	if err := json.Unmarshal([]byte(raw), &req); err != nil {
		returnEnvelope(p, stack, failed("parse_request: "+err.Error()))
		return
	}
	returnEnvelope(p, stack, pctx.listdirPageEnvelope(req))
}

// listdirPageEnvelope answers one host_fs_listdir_page request.
func (pctx *pluginCtx) listdirPageEnvelope(req fsListdirPageRequest) envelope {
	if req.Order == listdirOrderSnapshot {
		page, err := pctx.snapshotPage(req)
		if err != nil {
			return failed(err.Error())
		}
		return okData(page)
	}
	page, err := pctx.listdirPage(req)
	if err != nil {
		return failed(err.Error())
	}
	return okData(page)
}

// listdirPage serves one host_fs_listdir_page request in the order it
// asks for.
func (pctx *pluginCtx) listdirPage(req fsListdirPageRequest) (fsListdirPage, error) {
	if req.Order == listdirOrderFS {
		return pctx.streamPage(req)
	}
	return pctx.namePage(req.Path, req.Cursor, req.Limit)
}

// namePage serves one name-order page of the directory at path.
func (pctx *pluginCtx) namePage(path, cursor string, limit int) (fsListdirPage, error) {
	d, _, err := pctx.openFSDir(path)
	if err != nil {
		return fsListdirPage{}, err
	}
	defer d.Close()
	return listDirPage(d, cursor, limit)
}

// hostFSListdir implements the legacy host_fs_listdir: a plain path in,
// a bare array out. It returns the first page at listdirMaxLimit, so
// older plugins keep their response shape and still get a bounded
// listing instead of an error on large directories.
func (pctx *pluginCtx) hostFSListdir(_ context.Context, p *extism.CurrentPlugin, stack []uint64) {
	if !pctx.granted[pluginbundle.CapFSRead] {
		returnEnvelope(p, stack, denied("fs.read"))
		return
	}
	path, err := readStringArg(p, stack[0])
	if err != nil {
		returnEnvelope(p, stack, failed("read_path: "+err.Error()))
		return
	}
	page, err := pctx.namePage(path, "", listdirMaxLimit)
	if err != nil {
		returnEnvelope(p, stack, failed(err.Error()))
		return
	}
	returnEnvelope(p, stack, okData(page.Entries))
}

func (pctx *pluginCtx) hostFSStat(_ context.Context, p *extism.CurrentPlugin, stack []uint64) {
	if !pctx.granted[pluginbundle.CapFSRead] {
		returnEnvelope(p, stack, denied("fs.read"))
		return
	}
	path, err := readStringArg(p, stack[0])
	if err != nil {
		returnEnvelope(p, stack, failed("read_path: "+err.Error()))
		return
	}
	e, err := pctx.statEntry(path)
	if err != nil {
		returnEnvelope(p, stack, failed(err.Error()))
		return
	}
	returnEnvelope(p, stack, okData(e))
}

// openFSRead checks path against the fs.read allowlist and opens it.
func (pctx *pluginCtx) openFSRead(path string) (*os.File, error) {
	clean, err := pctx.checkFSReadPath(path)
	if err != nil {
		return nil, unresolvedAs("open", err)
	}
	f, err := openFileChecked(clean, pctx.fsReadAllowed)
	if err != nil {
		return nil, fmt.Errorf("open: %w", err)
	}
	return f, nil
}

// openFSDir checks path against the fs.read allowlist and opens it as a
// directory. It also returns the resolved path.
func (pctx *pluginCtx) openFSDir(path string) (*fsDir, string, error) {
	clean, err := pctx.checkFSReadPath(path)
	if err != nil {
		return nil, "", unresolvedAs("readdir", err)
	}
	d, err := openDirChecked(clean, pctx.fsReadAllowed)
	if err != nil {
		return nil, "", fmt.Errorf("readdir: %w", err)
	}
	return d, clean, nil
}

// statFS checks path against the fs.read allowlist and stats what it
// resolves to. A link that does not resolve is reported itself, when it
// is in the allowlist: that is what a listing says about it too.
func (pctx *pluginCtx) statFS(path string) (fs.FileInfo, error) {
	clean, err := pctx.checkFSReadPath(path)
	if isUnresolved(err) {
		if link, lerr := pctx.checkFSReadlinkPath(path); lerr == nil {
			clean, err = link, nil
		}
	}
	if err != nil {
		return nil, unresolvedAs("stat", err)
	}
	st, err := lstatChecked(clean, pctx.fsReadAllowed)
	if err != nil {
		return nil, fmt.Errorf("stat: %w", err)
	}
	return st, nil
}

// statEntry is statFS in its wire shape.
func (pctx *pluginCtx) statEntry(path string) (fsListEntry, error) {
	st, err := pctx.statFS(path)
	if err != nil {
		return fsListEntry{}, err
	}
	return newFSListEntry(st, func() (string, error) {
		link, err := pctx.checkFSReadlinkPath(path)
		if err != nil {
			return "", err
		}
		return readlinkChecked(link, pctx.fsReadAllowed)
	}), nil
}

// isUnresolved reports whether err is checkFSReadPath's answer for a
// path in the allowlist that does not resolve.
func isUnresolved(err error) bool {
	var pe *fs.PathError
	return errors.As(err, &pe)
}

// unresolvedAs prefixes such an error with the operation that failed,
// so it reads like the operation's own; other errors stay as they are.
func unresolvedAs(op string, err error) error {
	if isUnresolved(err) {
		return fmt.Errorf("%s: %w", op, err)
	}
	return err
}

// fsReadlinkResult is envelope.Data for host_fs_readlink.
type fsReadlinkResult struct {
	// Target is the link's contents exactly as readlink(2) returns
	// them: possibly relative, possibly dangling, possibly outside the
	// allowlist, and for /proc magic links possibly not a path at all
	// ("pipe:[123]", "/srv/app (deleted)"). It is never followed.
	Target string `json:"target"`
}

// hostFSReadlink implements host_fs_readlink: a plain absolute path in,
// {"target": "<raw link contents>"} out. Gated by fs.read; the link
// path itself (not its target) must be inside the allowlist, see
// checkFSReadlinkPath.
func (pctx *pluginCtx) hostFSReadlink(_ context.Context, p *extism.CurrentPlugin, stack []uint64) {
	path, err := readStringArg(p, stack[0])
	if err != nil {
		returnEnvelope(p, stack, failed("read_path: "+err.Error()))
		return
	}
	returnEnvelope(p, stack, pctx.fsReadlink(path))
}

// fsReadlink is hostFSReadlink without the wasm memory plumbing.
func (pctx *pluginCtx) fsReadlink(path string) envelope {
	if !pctx.granted[pluginbundle.CapFSRead] {
		return denied("fs.read")
	}
	link, err := pctx.checkFSReadlinkPath(path)
	if err != nil {
		return failed(err.Error())
	}
	st, err := lstatChecked(link, pctx.fsReadAllowed)
	if err != nil {
		return failed("readlink: " + err.Error())
	}
	if st.Mode()&os.ModeSymlink == 0 {
		return failed("not_a_symlink")
	}
	target, err := readlinkChecked(link, pctx.fsReadAllowed)
	if err != nil {
		return failed("readlink: " + err.Error())
	}
	return okData(fsReadlinkResult{Target: target})
}

// checkFSReadlinkPath is checkFSReadPath for host_fs_readlink, where the
// object being read is the link itself. checkFSReadPath resolves every
// symlink eagerly, final component included, so it would check (and
// return) the link's target instead: a link inside the allowlist
// pointing out of it would be denied, and one outside pointing in would
// be allowed. Here:
//
//   - the path must be absolute and is cleaned lexically, so ".." can
//     only climb within the string ("/allowed/../etc/x" is "/etc/x");
//   - every component except the last is resolved (resolveForCreate on
//     the parent), so a parent directory that is itself a symlink out
//     of the allowlist is judged by where it really points, and a
//     missing parent below such a symlink is not an existence oracle;
//   - the last component is not resolved: the resolved parent joined
//     with the link's own name must be inside the allowlist.
//
// The returned path is the one to pass to readlinkChecked: its parent
// has no symlinks left.
func (pctx *pluginCtx) checkFSReadlinkPath(path string) (string, error) {
	if pctx.manifest == nil || pctx.manifest.Capabilities.FSRead == nil {
		return "", errors.New("capability_denied: fs.read (no manifest spec)")
	}
	if !filepath.IsAbs(path) {
		return "", errors.New("path_not_absolute")
	}
	clean := pctx.procPath(filepath.Clean(path))
	link := clean
	if parent := filepath.Dir(clean); parent != clean {
		resolvedParent, err := resolveForCreate(parent)
		if err != nil {
			return "", err
		}
		link = filepath.Join(resolvedParent, filepath.Base(clean))
	}
	if !pctx.fsReadAllowed(link) {
		return "", errors.New("capability_denied: path_not_in_allowlist")
	}
	return link, nil
}

// checkFSReadPath resolves the requested path, verifies it does not
// escape the manifest's allowlist via symlinks or "..", and returns
// the resolved absolute path. Symlinks are resolved eagerly so a
// symlink from /etc/nginx/foo -> /etc/shadow is rejected even though
// /etc/nginx is allowed.
//
// The returned path is for the *Checked functions in host_fs_at.go,
// which open it without following links again. A path that does not
// resolve is not returned at all: usually it does not exist, and the
// error (an *fs.PathError, see isUnresolved) says so instead of
// "denied" when the path as given is inside the allowlist.
func (pctx *pluginCtx) checkFSReadPath(path string) (string, error) {
	if pctx.manifest.Capabilities.FSRead == nil {
		return "", errors.New("capability_denied: fs.read (no manifest spec)")
	}
	if !filepath.IsAbs(path) {
		return "", errors.New("path_not_absolute")
	}
	clean := pctx.procPath(filepath.Clean(path))
	resolved, err := filepath.EvalSymlinks(clean)
	if err != nil {
		if !pctx.fsReadAllowed(clean) {
			return "", errors.New("capability_denied: path_not_in_allowlist")
		}
		if resolvesByFinalPath && !errors.Is(err, fs.ErrNotExist) {
			return clean, nil
		}
		// The error names the component that failed, which can be a
		// link's target; report the requested path only.
		var pe *fs.PathError
		if errors.As(err, &pe) {
			err = pe.Err
		}
		return "", &fs.PathError{Op: "open", Path: clean, Err: err}
	}
	if pctx.fsReadAllowed(resolved) {
		return resolved, nil
	}
	return "", errors.New("capability_denied: path_not_in_allowlist")
}

// procPath maps a cleaned /proc path into pctx.procRoot when the test
// seam is set; otherwise (always, in production) it returns clean. The
// mapped path then goes through the allowlist like any other.
func (pctx *pluginCtx) procPath(clean string) string {
	if pctx.procRoot == "" {
		return clean
	}
	if rest, ok := strings.CutPrefix(clean, "/proc"); ok && (rest == "" || rest[0] == '/') {
		return filepath.Join(pctx.procRoot, rest)
	}
	return clean
}

// fsReadAllowed reports whether an already-resolved absolute path is
// covered by the manifest's fs.read allowlist. The caller has checked
// that the manifest has an fs.read spec.
func (pctx *pluginCtx) fsReadAllowed(resolved string) bool {
	for _, allowed := range pctx.manifest.Capabilities.FSRead.Paths {
		if pctx.fsReadAllowedEntry(resolved, allowed) {
			return true
		}
	}
	return false
}

// fsReadAllowedEntry matches one fs.read allowlist entry. A leading
// "~/" is expanded against the agent user's home directory, mirroring
// fs.write. Only the home prefix is resolved through symlinks; the tail
// below home is re-attached un-followed so a symlink inside the allowed
// directory cannot widen the allowlist.
func (pctx *pluginCtx) fsReadAllowedEntry(resolved, allowed string) bool {
	if pluginbundle.IsHomeRelativePath(allowed) || allowed == "~" {
		home, err := pluginHomeDir()
		if err != nil {
			return false
		}
		resolvedHome := filepath.Clean(home)
		if rh, err := filepath.EvalSymlinks(resolvedHome); err == nil {
			resolvedHome = rh
		}
		under := func(home string) bool {
			expanded := home
			if allowed != "~" {
				rest := filepath.FromSlash(allowed[2:])
				expanded = filepath.Clean(filepath.Join(home, rest))
			}
			if hasGlobMeta(expanded) {
				return matchGlob(expanded, resolved, '/')
			}
			return pathHasPrefix(resolved, expanded)
		}
		return matchEntry(resolvedHome, under)
	}
	// Glob pattern (`*`, `**`, `?`): match the resolved path
	// directly. EvalSymlinks doesn't apply (the pattern isn't a
	// real path). pathSep='/' stops single `*` from crossing
	// directory boundaries; `**` is the explicit "recurse" form.
	if hasGlobMeta(allowed) {
		return matchGlob(allowed, resolved, '/')
	}
	allowedClean, _ := filepath.EvalSymlinks(allowed)
	if allowedClean == "" {
		allowedClean = filepath.Clean(allowed)
	}
	return matchEntry(allowedClean, func(entry string) bool { return pathHasPrefix(resolved, entry) })
}

// matchEntry tries an allowlist entry as resolved and, on Windows, in
// the form final paths have (see finalForm).
func matchEntry(entry string, match func(entry string) bool) bool {
	if match(entry) {
		return true
	}
	final, ok := finalForm(entry)
	return ok && match(final)
}

// pathHasPrefix reports whether `p` is `prefix` or descends from it.
// Component-aware (so "/etc/nginx2" is NOT under "/etc/nginx"). Root
// prefix "/" is special-cased: any absolute path descends from it,
// matching the everyday "give the plugin full read access" intent of
// fs.read.paths=["/"] (used by the system ListDir / Stat plugins).
func pathHasPrefix(p, prefix string) bool {
	if p == prefix {
		return true
	}
	if prefix == string(filepath.Separator) {
		// Root: every absolute path is under it. The general suffix
		// check below would reject "/tmp/foo" because rest[0]=='t' is
		// not the separator — that logic is right for "/etc" but
		// wrong for "/" because the separator is the prefix itself.
		return filepath.IsAbs(p)
	}
	if !strings.HasPrefix(p, prefix) {
		return false
	}
	rest := p[len(prefix):]
	return len(rest) > 0 && rest[0] == filepath.Separator
}

// resolveForCreate turns a cleaned absolute path into one with every
// symlink already followed, so an allowlist prefix check on the result
// says something true about where the bytes will actually land.
//
// filepath.EvalSymlinks fails outright when any component is missing,
// which is the normal case for a write: the plugin is creating the
// file. Resolving just the immediate parent (what this used to do) is
// only enough when exactly one component is missing. With two or more
// — /allowed/link/a/b, where /allowed/link is a symlink out of the
// tree — the parent (/allowed/link/a) does not exist either, so
// resolution failed there too and the raw, unresolved path was handed
// to the prefix check. It starts with /allowed, so it passed, and
// MkdirAll then walked straight through the symlink and wrote outside
// the allowlist.
//
// So walk up to the deepest ancestor that does exist, resolve that,
// and re-attach the components below it. Clean has already removed any
// "..", so the join cannot climb. One of those components can still be
// a link, one that does not resolve; the result names the link itself.
//
// Anything other than "does not exist" (a permission error partway up,
// say) is returned rather than swallowed: failing closed on a path we
// could not resolve is the safe direction for a capability check.
//
// The result is for the *Checked functions in host_fs_at.go, which act on
// it without following links.
func resolveForCreate(clean string) (string, error) {
	var missing []string
	cur := clean
	for {
		resolved, err := filepath.EvalSymlinks(cur)
		if err == nil {
			return filepath.Join(append([]string{resolved}, missing...)...), nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", fmt.Errorf("resolve_path: %w", err)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			// Root itself did not resolve; nothing left to walk up to.
			return "", errors.New("resolve_path: no resolvable ancestor")
		}
		missing = append([]string{filepath.Base(cur)}, missing...)
		cur = parent
	}
}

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
	"slices"
	"sort"
	"strings"

	extism "github.com/extism/go-sdk"

	"github.com/WangYihang/Platypus/internal/agent/lookonly"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

// Reading files, within capabilities.fs.read.paths and with CapFSRead. Links
// are followed before the check, so one that leads out of an allowed directory
// is refused. host_fs_readlink reads the link itself, see checkFSReadlinkPath.

// posixMode returns the mode as stat(2) has it: rwx, SUID, SGID and sticky. Go
// keeps the last three in other places, and plugins such as sys-security look
// at them.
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
	// Mode has the permission bits, and SUID (0o4000), SGID (0o2000) and
	// sticky (0o1000). Always sent, so that a missing mode means unknown and
	// not 0; agents before #566 left 0 out.
	Mode uint32 `json:"mode"`
	// IsLink marks a symbolic link, and a junction or a mounted folder of
	// Windows; Mode and Size are then the link's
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
	if maybeLink(info.Mode()) {
		target, err := readlink()
		e.IsLink, e.LinkTarget = e.IsLink || err == nil, target
	}
	if uid, gid, ok := fileOwner(info); ok {
		e.UID, e.GID = &uid, &gid
	}
	return e
}

// maybeLink reports whether m can be that of a link. Junctions and mounted
// folders of Windows are irregular to Go, as are files kept in a cloud, which
// cannot be read as a link.
func maybeLink(m fs.FileMode) bool { return m&(fs.ModeSymlink|fs.ModeIrregular) != 0 }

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
	// Not limited by st.Size(): files of /proc and /sys say 0 and have
	// content. One byte more than allowed shows that a file is too large.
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
	// ToStream sends header and range to the active stream instead, see
	// host_fs_send.go.
	ToStream bool `json:"to_stream"`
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

// hostFSReadRange reads a part of a regular file. It opens the file at each
// call: with chunks of 64 to 256 KiB that costs little, and there is no handle
// to keep for a plugin.
func (pctx *pluginCtx) hostFSReadRange(ctx context.Context, p *extism.CurrentPlugin, stack []uint64) {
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
	if req.ToStream {
		returnEnvelope(p, stack, pctx.sendRange(ctx, f, st, req))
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

// Pages of a directory, so that a plugin's memory depends on the page and not
// on the directory. host_fs_listdir_page takes and returns, in the usual
// envelope,
//
//	{"path": "/abs/dir", "cursor": "<opaque>", "limit": N}
//	{"entries": [fsListEntry...], "next_cursor": "<opaque>"}
//
// in the byte order of the names. The cursor holds the last name of a page and
// the next one starts after it, so it stays valid when entries come or go. It
// is empty on the last page.
//
// "order": "fs" lists in the order of the file system
// (host_fs_listdir_stream.go), "order": "snapshot" pages a copy that can be
// sorted and filtered (host_fs_listdir_snapshot.go).
//
// host_fs_listdir, for old plugins, takes a path and returns the first page at
// the largest size, without a word on what is missing.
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

	// Browse-snapshot fields, used with Order "snapshot"; see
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

	user string // of the host, "" for the agent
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

// readDirPage returns the first limit entries of d, just opened, whose names
// sort after `after` ("" = from the start), and whether there are more.
//
// It reads the whole directory for each page and keeps the limit+1 smallest
// names in a heap: memory is bounded and the cursor needs no state, but all
// pages of n entries take O(n²/limit). For 289,000 entries and pages of 1,000
// that is 290 full reads; plugins stop at their own limits before.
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
func (pctx *pluginCtx) hostFSListdirPage(ctx context.Context, p *extism.CurrentPlugin, stack []uint64) {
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
	req.user = userName(ctx)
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

// errNotTheirFile refuses a file in a user's directory that belongs to another
// and is not for everybody. Collectors show the text as it is.
var errNotTheirFile = errors.New("not read: belongs to another user")

// openFSRead checks path against the fs.read allowlist and opens it.
func (pctx *pluginCtx) openFSRead(path string) (*os.File, error) {
	t, err := pctx.findFSRead(path)
	if err != nil {
		return nil, unresolvedAs("open", err)
	}
	defer t.close()
	if err := pctx.lookOnlyReadCheck(path, t.path, opRead); err != nil {
		return nil, err
	}
	f, err := t.open(pctx.fsReadAllowed)
	if err != nil {
		if errors.Is(err, errNotTheirFile) {
			return nil, err
		}
		return nil, fmt.Errorf("open: %w", err)
	}
	return f, nil
}

// openFSDir checks path against the fs.read allowlist and opens it as a
// directory. It also returns the resolved path.
func (pctx *pluginCtx) openFSDir(path string) (*fsDir, string, error) {
	t, err := pctx.findFSRead(path)
	if err != nil {
		return nil, "", unresolvedAs("readdir", err)
	}
	defer t.close()
	if err := pctx.lookOnlyReadCheck(path, t.path, opListDir); err != nil {
		return nil, "", err
	}
	d, err := t.openDir(pctx.fsReadAllowed)
	if err != nil {
		return nil, "", fmt.Errorf("readdir: %w", err)
	}
	return d, t.path, nil
}

// statFS checks path against the fs.read allowlist and stats what it
// resolves to. A link that does not resolve is reported itself, when it
// is in the allowlist: that is what a listing says about it too.
func (pctx *pluginCtx) statFS(path string) (fs.FileInfo, error) {
	t, err := pctx.findFSRead(path)
	if isUnresolved(err) {
		if st, cerr, handled := pctx.statFSUnresolved(path); handled {
			return st, cerr
		}
	}
	if err != nil {
		return nil, unresolvedAs("stat", err)
	}
	defer t.close()
	if err := pctx.lookOnlyReadCheck(path, t.path, opStat); err != nil {
		return nil, err
	}
	st, err := t.lstat(pctx.fsReadAllowed)
	if err != nil {
		return nil, fmt.Errorf("stat: %w", err)
	}
	if st.Mode()&fs.ModeIrregular != 0 {
		if followed, ok := t.followIrregular(pctx.fsReadAllowed); ok {
			return followed, nil
		}
	}
	return st, nil
}

// statFSUnresolved stats a readable path that resolves only through a readlink
// (an allowlisted symlink whose chain findFSRead could not walk). handled is
// false when the path is not such a readlink, so the caller reports the
// original error.
func (pctx *pluginCtx) statFSUnresolved(path string) (info fs.FileInfo, err error, handled bool) {
	link, lerr := pctx.checkFSReadlinkPath(path)
	if lerr != nil {
		return nil, nil, false
	}
	if cerr := pctx.lookOnlyReadCheck(path, link, opStat); cerr != nil {
		return nil, cerr, true
	}
	st, serr := lstatChecked(link, pctx.fsReadAllowed)
	if serr != nil {
		return nil, fmt.Errorf("stat: %w", serr), true
	}
	return st, nil, true
}

// followIrregular re-stats an irregular entry (a Windows junction) by opening
// it: EvalSymlinks follows no junctions, but opening one does. ok is false when
// it cannot be opened or re-stated, so the caller keeps the lstat result.
func (t *fsTarget) followIrregular(allow allowFunc) (fs.FileInfo, bool) {
	f, err := t.open(allow)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	followed, err := f.Stat()
	if err != nil {
		return nil, false
	}
	return followed, true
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

// isUnresolved reports whether err is findFSRead's answer for a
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
	if cerr := pctx.lookOnlyReadCheck(path, link, opReadlink); cerr != nil {
		return failed(cerr.Error())
	}
	st, err := lstatChecked(link, pctx.fsReadAllowed)
	if err != nil {
		return failed("readlink: " + err.Error())
	}
	if !maybeLink(st.Mode()) {
		return failed("not_a_symlink")
	}
	target, err := readlinkChecked(link, pctx.fsReadAllowed)
	if err != nil {
		return failed("readlink: " + err.Error())
	}
	// Under look-only the /proc/<pid>/fd give-back (netFDGiveBack) lets the two
	// socket readers map a socket to its process; it must not disclose the path
	// of any other kind of open file, so an fd link is answered only when it
	// names a socket. Other readers never reach an fd link (the check above
	// refuses it), so this narrows only the give-back.
	if fdReadlinkWithheld(lookonly.Active(), link, target) {
		return failed("not_found")
	}
	return okData(fsReadlinkResult{Target: target})
}

// checkFSReadlinkPath is findFSRead for host_fs_readlink, which reads the
// link itself. findFSRead would judge the target instead. Here:
//
//   - the path must be absolute, and ".." can only climb within the string
//     ("/allowed/../etc/x" is "/etc/x");
//   - every component except the last is resolved, so a parent that is a
//     link out of the allowlist is judged by where it leads, and a missing
//     parent below such a link does not tell what exists;
//   - the last is not resolved: the resolved parent with the link's own
//     name must be inside the allowlist.
//
// The result is for readlinkChecked: its parent has no links left.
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
	return notOfAgent(link)
}

// findFSRead resolves path with all its links and returns what is there if that is
// inside the allowlist: a link from /etc/nginx/foo to /etc/shadow is refused
// although /etc/nginx is allowed.
//
// The caller closes the result. It opens what was found, without following links
// again, and refuses some of what a user of the host linked to (see fsTarget),
// except to a plugin that may read everything anyway.
//
// For a path that does not resolve, usually because it does not exist, the error
// says so (isUnresolved) instead of "denied", if the path as given is inside the
// allowlist.
func (pctx *pluginCtx) findFSRead(path string) (*fsTarget, error) {
	if pctx.manifest.Capabilities.FSRead == nil {
		return nil, errors.New("capability_denied: fs.read (no manifest spec)")
	}
	if !filepath.IsAbs(path) {
		return nil, errors.New("path_not_absolute")
	}
	clean := pctx.procPath(filepath.Clean(path))
	t, err := targetOf(clean)
	if err != nil {
		if !pctx.fsReadAllowed(clean) {
			return nil, errors.New("capability_denied: path_not_in_allowlist")
		}
		if resolvesByFinalPath && !errors.Is(err, fs.ErrNotExist) {
			return &fsTarget{path: clean}, nil
		}
		// The error names the component that failed, which can be a
		// link's target; report the requested path only.
		if pe, ok := errors.AsType[*fs.PathError](err); ok {
			err = pe.Err
		}
		return nil, &fs.PathError{Op: "open", Path: clean, Err: err}
	}
	if pctx.fsReadAllowed(t.path) {
		if _, err := notOfAgent(t.path); err != nil {
			t.close()
			return nil, err
		}
		if slices.Contains(pctx.manifest.Capabilities.FSRead.Paths, "/") {
			t.anyOwner()
		}
		return t, nil
	}
	t.close()
	return nil, errors.New("capability_denied: path_not_in_allowlist")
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
		home, err := HomeDir()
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

// resolveForCreate returns a cleaned absolute path with every link followed,
// so that a check of it says where the bytes will land.
//
// filepath.EvalSymlinks fails when a component is missing, as for a new file.
// Resolving only the parent is not enough: with /allowed/link leading out, the
// parent of /allowed/link/a/b is missing too, and the path as given would pass
// the check. So this resolves the deepest ancestor that exists and appends the
// rest, which has no ".." after Clean. If a link in the rest does not resolve,
// the result names the link itself.
//
// Any error but "does not exist" is returned: what cannot be resolved must not
// be allowed.
//
// The result is for the *Checked functions in host_fs_at.go, which act on it
// without following links.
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

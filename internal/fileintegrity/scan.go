package fileintegrity

import (
	"crypto/hmac"
	"crypto/md5" //nolint:gosec // G501: what dpkg compares with
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/cryptobox"
	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/storage"
)

// MaxContent is up to which size the content of a file is kept.
const MaxContent = 256 << 10

// A file that had more than busyVersions versions within busySpan keeps the
// content of the first of each day, and of those that count.
const (
	busyVersions = 20
	busySpan     = 7 * 24 * time.Hour
)

// Key makes the hashes of states. It follows from the key that the server
// encrypts with, so a copy of the database is not enough to guess a password
// from the hash of the file it is in.
type Key []byte

// NewKey is the server's key. The error is that of cryptobox.
func NewKey() (Key, error) { return cryptobox.Derive("platypus-file-integrity/v1") }

func (k Key) hash(v any) string {
	mac := hmac.New(sha256.New, k)
	_ = json.NewEncoder(mac).Encode(v) // of plain fields, into a hash
	return hex.EncodeToString(mac.Sum(nil)[:16])
}

// Seen is a file as the plugin reports it, of integrity.rs.
type Seen struct {
	Path    string  `json:"path"`
	Type    string  `json:"type"`
	Target  string  `json:"target"`
	SHA256  string  `json:"sha256"`
	Size    int64   `json:"size"`
	Mode    uint32  `json:"mode"`
	UID     *uint32 `json:"uid"`
	GID     *uint32 `json:"gid"`
	MTime   int64   `json:"mtime_unix"`
	Private string  `json:"private"`
	Error   string  `json:"error"`
	Content *string `json:"content"`
}

func (s *Seen) state(ownerOnly bool) storage.FileState {
	st := storage.FileState{
		Type: s.Type, Target: s.Target, SHA256: s.SHA256, Size: s.Size, Mode: s.Mode, UID: s.UID, GID: s.GID, ModifiedAt: s.MTime,
		Private: s.Private, OwnerOnly: ownerOnly,
	}
	if s.Private != "" {
		st.SHA256 = ""
	}
	return st
}

// stateHash covers what makes a state another one: not the time, and the size
// only when there is no checksum.
func (k Key) stateHash(s *Seen, ownerOnly bool) string {
	of := *s
	of.Path, of.MTime, of.Private, of.Content = "", 0, "", nil
	if s.SHA256 != "" || ownerOnly || s.Type != storage.FileTypeFile {
		of.Size = 0
	}
	return k.hash(of)
}

// Unread is a file, or a directory with what is below it, that a scan could
// not look at.
type Unread struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// Head is the head of a host's last scan.
type Head struct {
	hostaudit.Coverage
	Files  int      `json:"files"`
	Unread []Unread `json:"unread,omitempty"`
	// Entries are those it looked at, and Stopped is why it ended early: a
	// file that turns up later was not there only if it would have been seen.
	Entries []storage.FileWatchEntry `json:"entries"`
	Stopped string                   `json:"stopped,omitempty"`
	// BaselineAt is the first scan.
	BaselineAt int64 `json:"baseline_at_unix"`
	// KeyID changes with the key of the server.
	KeyID string `json:"key_id"`
}

// covered says whether the scan would have seen file.
func (h *Head) covered(file string) bool {
	return h != nil && h.Stopped == "" && Covering(h.Entries, file) != nil && !h.unread(file)
}

func (h *Head) unread(file string) bool {
	return slices.ContainsFunc(h.Unread, func(u Unread) bool {
		return file == u.Path || strings.HasPrefix(file, strings.TrimSuffix(u.Path, "/")+"/")
	})
}

// Delivered is a file as its package has it, of checksums.rs.
type Delivered struct {
	Path    string  `json:"path"`
	Package string  `json:"package"`
	Sum     string  `json:"sum"`
	Same    bool    `json:"same"`
	Mode    *uint32 `json:"mode"`
	Root    bool    `json:"root"`
}

// Scan is what one scan of a host saw.
type Scan struct {
	Key     Key
	At      int64
	Entries []storage.FileWatchEntry
	Files   []*Seen
	Stopped string
	// Stored says which contents are kept, by SHA-256.
	Stored map[string]bool
	// Packages are the files that a package has, by path. Contents are for
	// comparing with an MD5, by SHA-256.
	Packages map[string]Delivered
	Contents func(sha256 string) []byte
	// PackagesUnknown is why the package manager did not answer.
	PackagesUnknown string
}

// NewStates are the files that are not in the state that is known of them.
func (s *Scan) NewStates(known []*storage.WatchedFile) []*Seen {
	hashes := map[string]string{}
	for _, w := range known {
		hashes[w.Path] = w.StateHash
	}
	var out []*Seen
	for _, f := range s.Files {
		if e := Covering(s.Entries, f.Path); f.Error == "" && e != nil && hashes[f.Path] != s.Key.stateHash(f, e.OwnerOnly) {
			out = append(out, f)
		}
	}
	return out
}

// Compare says what is new since the last scan, old, which is nil before the
// first. recent returns the versions of a file since busySpan.
func (s *Scan) Compare(old *Head, files []*storage.WatchedFile, recent func(path string, since int64) ([]*storage.FileVersion, error)) (*Head, *storage.FileScan, error) {
	head := s.head(old)
	c := &comparison{Scan: s, old: old, head: head, out: &storage.FileScan{Close: map[string]string{}}, recent: recent}
	known := map[string]*storage.WatchedFile{}
	for _, w := range files {
		known[w.Path] = w
	}
	seen := map[string]bool{}
	for _, f := range s.Files {
		if f.Error != "" {
			head.Unread = append(head.Unread, Unread{f.Path, f.Error})
			head.Missing(f.Path + ": " + f.Error)
			continue
		}
		if e := Covering(s.Entries, f.Path); e != nil && !seen[f.Path] {
			seen[f.Path] = true
			head.Files++
			if err := c.file(f, e, known[f.Path]); err != nil {
				return nil, nil, err
			}
		}
	}
	for _, w := range files {
		if seen[w.Path] {
			continue
		}
		if err := c.notSeen(w); err != nil {
			return nil, nil, err
		}
	}
	return head, c.out, nil
}

// head is the head of the scan before any file is looked at.
func (s *Scan) head(old *Head) *Head {
	head := &Head{
		Coverage: hostaudit.Coverage{CollectedAtUnix: s.At, Warnings: []hostaudit.Warning{}},
		Entries:  s.Entries, Stopped: s.Stopped, BaselineAt: s.At, KeyID: s.Key.hash("id")[:8],
	}
	if old != nil {
		head.BaselineAt = old.BaselineAt
	}
	if s.Stopped != "" {
		head.Missing(s.Stopped + ": the files after that were not looked at")
	}
	if s.PackagesUnknown != "" {
		head.Warnings = append(head.Warnings, hostaudit.Warning{
			Code: "packages", Message: "not known which files are as their package delivers them: " + hostaudit.OneLine(s.PackagesUnknown),
		})
	}
	return head
}

type comparison struct {
	*Scan
	old    *Head
	head   *Head
	out    *storage.FileScan
	recent func(path string, since int64) ([]*storage.FileVersion, error)
}

// notSeen is about a known file that the scan did not report.
func (c *comparison) notSeen(w *storage.WatchedFile) error {
	e := Covering(c.Entries, w.Path)
	switch {
	case e == nil:
		c.out.Forget = append(c.out.Forget, w.Path)
		if w.Review == storage.FileOpen {
			c.out.Close[w.ID] = storage.FileUnwatched
		}
		return nil
	case c.Stopped != "" || c.head.unread(w.Path) || w.State.Type == storage.FileTypeMissing:
		return nil
	}
	return c.file(&Seen{Path: w.Path, Type: storage.FileTypeMissing}, e, w)
}

// severityOf is that of the entry, but a file that everybody may write to is
// at least high.
func severityOf(e *storage.FileWatchEntry, st *storage.FileState) string {
	const others, sticky = 0o002, 0o1000
	open := st.Mode&others != 0 && st.Mode&sticky == 0
	if open && storage.CompareSeverity(e.Severity, storage.SeverityHigh) < 0 {
		return storage.SeverityHigh
	}
	return e.Severity
}

// withOwner is f with the owner known before, when the agent does not say it:
// that of v2.0.0-rc.1 does not, and may come back to a host.
func withOwner(f *Seen, was *storage.WatchedFile) *Seen {
	if was == nil || f.UID != nil || f.GID != nil || f.Type != was.State.Type {
		return f
	}
	of := *f
	of.UID, of.GID = was.State.UID, was.State.GID
	return &of
}

func (c *comparison) file(f *Seen, e *storage.FileWatchEntry, was *storage.WatchedFile) error {
	f = withOwner(f, was)
	v := &storage.FileVersion{
		Path: f.Path, SeenAt: c.At, State: f.state(e.OwnerOnly), StateHash: c.Key.stateHash(f, e.OwnerOnly),
	}
	v.Severity = severityOf(e, &v.State)
	if v.State.SHA256 != "" && c.Stored[v.State.SHA256] {
		v.ContentHash = v.State.SHA256
	}
	switch {
	case was == nil && !c.old.covered(f.Path):
		v.Review = storage.FileBaseline
		v.Package = c.deliveredBy(f, nil)
	case was == nil:
		c.changed(v, f, nil)
	case was.StateHash == v.StateHash || c.describedAnew(was, &v.State):
		c.update(was, v)
		return nil
	default:
		c.changed(v, f, was)
		if err := c.thin(was); err != nil {
			return err
		}
	}
	c.out.Versions = append(c.out.Versions, v)
	return nil
}

// describedAnew: the hash is another one because the server has a new key, or
// looks at more or less than before, or the agent now says who owns the file,
// and nothing else differs.
func (c *comparison) describedAnew(was *storage.WatchedFile, now *storage.FileState) bool {
	a, b := was.State, *now
	ownerKnown := a.UID == nil && a.GID == nil && b.UID != nil
	if !ownerKnown && a.OwnerOnly == b.OwnerOnly && c.old != nil && c.old.KeyID == c.head.KeyID {
		return false
	}
	if ownerKnown {
		a.UID, a.GID = b.UID, b.GID
	}
	if a.OwnerOnly != b.OwnerOnly {
		a.OwnerOnly, a.SHA256, a.Size = b.OwnerOnly, b.SHA256, b.Size
	}
	a.ModifiedAt, a.Private = b.ModifiedAt, b.Private
	return sameJSON(a, b)
}

func sameJSON(a, b any) bool {
	x, errX := json.Marshal(a)
	y, errY := json.Marshal(b)
	return errX == nil && errY == nil && string(x) == string(y)
}

// update keeps the version of an unchanged file up to date.
func (c *comparison) update(was *storage.WatchedFile, v *storage.FileVersion) {
	if was.StateHash == v.StateHash && was.Severity == v.Severity && was.ContentHash == v.ContentHash {
		return
	}
	now := was.FileVersion
	now.Severity, now.State, now.StateHash, now.ContentHash = v.Severity, v.State, v.StateHash, v.ContentHash
	c.out.Update = append(c.out.Update, &now)
}

// changed completes v, what became of was, nil for a file that was not there.
func (c *comparison) changed(v *storage.FileVersion, f *Seen, was *storage.WatchedFile) {
	missing := &Seen{Type: storage.FileTypeMissing}
	accepted := ""
	var before *storage.FileState
	if was != nil {
		before, v.BaseID, accepted = &was.State, was.AcceptedID, was.AcceptedHash
	}
	if v.BaseID == "" {
		accepted = c.Key.stateHash(missing, v.State.OwnerOnly)
	}
	v.AfterAt = c.old.CollectedAtUnix
	switch {
	case v.State.Type == storage.FileTypeMissing:
		v.Change = storage.ChangeRemoved
	case before == nil || before.Type == storage.FileTypeMissing:
		v.Change = storage.ChangeAdded
	default:
		v.Change = storage.ChangeChanged
	}
	closed := storage.FileSuperseded
	switch v.Package = c.deliveredBy(f, before); {
	case v.StateHash == accepted:
		v.Review, closed = storage.FileUndone, storage.FileUndone
	case v.Package != "":
		v.Review = storage.FilePackage
	default:
		v.Review = storage.FileOpen
	}
	if was != nil && was.Review == storage.FileOpen {
		c.out.Close[was.ID] = closed
	}
}

// deliveredBy names the package that delivers f as it is now, "" for none.
// before is its state until now, nil when it was not there.
func (c *comparison) deliveredBy(f *Seen, before *storage.FileState) string {
	d, ok := c.Packages[f.Path]
	if !ok || f.Type != storage.FileTypeFile || f.SHA256 == "" || !d.Same && !c.sumIs(f.SHA256, d.Sum) {
		return ""
	}
	if before != nil && before.Type != storage.FileTypeFile {
		before = nil
	}
	if !d.ownerFits(f, before) || !d.modeFits(f, before) {
		return ""
	}
	return d.Package
}

// ownerFits: root has the file, or if the package gives it to somebody else,
// who had it before.
func (d *Delivered) ownerFits(f *Seen, before *storage.FileState) bool {
	is := func(a, b *uint32) bool { return a != nil && b != nil && *a == *b }
	root := new(uint32)
	return is(f.UID, root) && is(f.GID, root) || !d.Root && before != nil && is(f.UID, before.UID) && is(f.GID, before.GID)
}

// modeFits: without a mode of the package it must be as before, or harmless.
func (d *Delivered) modeFits(f *Seen, before *storage.FileState) bool {
	const special = 0o7022
	switch {
	case d.Mode != nil:
		return f.Mode == *d.Mode
	case before != nil:
		return f.Mode == before.Mode
	}
	return f.Mode&special == 0
}

func (s *Scan) sumIs(sha, sum string) bool {
	if len(sum) != 2*md5.Size {
		return sum == sha
	}
	content := s.Contents(sha)
	if content == nil {
		return false
	}
	got := md5.Sum(content) //nolint:gosec // G401: what dpkg compares with
	return hex.EncodeToString(got[:]) == sum
}

// thin leaves out the content of the version before a new one when the file
// changes all the time, but for the first of each day.
func (c *comparison) thin(was *storage.WatchedFile) error {
	if was.ContentHash == "" || was.Change == "" || was.ID == was.AcceptedID {
		return nil
	}
	recent, err := c.recent(was.Path, c.At-int64(busySpan/time.Second))
	if err != nil || len(recent) <= busyVersions {
		return err
	}
	day := func(at int64) int64 { return at / (24 * 3600) }
	for _, v := range recent {
		if v.ID != was.ID && v.ContentHash != "" && day(v.SeenAt) == day(was.SeenAt) {
			c.out.DropContent = append(c.out.DropContent, was.ID)
			break
		}
	}
	return nil
}

// NoContent says why the content of v is not kept, "" when it is.
func NoContent(v *storage.FileVersion) string {
	st := &v.State
	switch {
	case v.ContentHash != "":
		return ""
	case st.Type == storage.FileTypeMissing, st.Type == storage.FileTypeDir, st.Type == storage.FileTypeOther:
		return NoContentNone
	case st.Private != "":
		return NoContentPrivate
	case st.OwnerOnly:
		return NoContentOwnerOnly
	case st.Size > MaxContent:
		return NoContentLarge
	case st.Type == storage.FileTypeLink && st.SHA256 == "":
		return NoContentNone
	}
	return NoContentDropped
}

// Reasons of NoContent.
const (
	NoContentNone      = "none"
	NoContentPrivate   = "private"
	NoContentOwnerOnly = "owner_only"
	NoContentLarge     = "too_large"
	// NoContentDropped: the file changes all the time, or could not be read.
	NoContentDropped = "not_kept"
)

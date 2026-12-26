package inventory

import (
	"context"
	"crypto/md5" //nolint:gosec // G501: what dpkg compares with
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/cryptobox"
	"github.com/WangYihang/Platypus/internal/hostfacts/fileintegrity"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// fileHost answers as the plugins do for a few files.
type fileHost struct {
	t     *testing.T
	files map[string]string
	mode  map[string]uint32
	// noOwner is how the agent of v2.0.0-rc.1 answers.
	noOwner  bool
	uid      map[string]uint32
	unread   []string
	stopped  string
	packages []item
	// read counts the contents that left the host.
	read int
	// beforeSaving runs when the contents were read.
	beforeSaving func()
}

func (h *fileHost) seen(path string, content bool) item {
	text, ok := h.files[path]
	if !ok {
		return item{"path": path, "type": "missing"}
	}
	sum := sha256.Sum256([]byte(text))
	it := item{"path": path, "type": "file", "sha256": hex.EncodeToString(sum[:]), "size": len(text), "mode": 0o644, "uid": 0, "gid": 0, "mtime_unix": 7}
	if m := h.mode[path]; m != 0 {
		it["mode"] = m
	}
	if u := h.uid[path]; u != 0 {
		it["uid"] = u
	}
	if h.noOwner {
		delete(it, "uid")
		delete(it, "gid")
	}
	if strings.HasPrefix(path, "/etc/shadow") {
		it["private"] = "password file"
	} else if content {
		h.read++
		it["content"] = base64.StdEncoding.EncodeToString([]byte(text))
	}
	return it
}

func (h *fileHost) answer(pc *v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
	var req struct {
		Entries []struct {
			Path    string `json:"path"`
			Content bool   `json:"content"`
		} `json:"entries"`
		Paths []string `json:"paths"`
	}
	if err := json.Unmarshal(pc.GetPayload(), &req); err != nil {
		h.t.Error(err)
	}
	items := []item{}
	switch pc.GetMethod() {
	case "hash_files":
		done := map[string]bool{}
		for _, e := range req.Entries {
			paths := []string{}
			for p := range h.files {
				if strings.HasPrefix(p, e.Path+"/") {
					paths = append(paths, p)
				}
			}
			slices.Sort(paths)
			for _, p := range append([]string{e.Path}, paths...) {
				if !done[p] && (p != e.Path || len(paths) == 0) {
					it := h.seen(p, false)
					if !e.Content {
						delete(it, "sha256")
					}
					items = append(items, it)
				}
				done[p] = true
			}
		}
		for _, p := range h.unread {
			items = slices.DeleteFunc(items, func(it item) bool { return strings.HasPrefix(it["path"].(string), p) })
			items = append(items, item{"path": p, "error": "permission denied"})
		}
		if h.stopped != "" {
			items = items[:1]
		}
		return pluginResp(item{"items": items, "done": true, "stopped": h.stopped})
	case "file_contents":
		// One a page.
		return pluginResp(item{"items": []item{h.seen(req.Paths[0], true)}, "done": len(req.Paths) == 1})
	case "config_checksums":
		if h.beforeSaving != nil {
			h.beforeSaving()
		}
		return pluginResp(item{"manager": "apt", "files": h.packages})
	}
	return &v2pb.PluginCallResponse{Error: "no such method"}
}

func (h *fileHost) deliver(path, text, pkg string) {
	h.files[path] = text
	sum := md5.Sum([]byte(text)) //nolint:gosec // G401: what dpkg compares with
	h.packages = []item{{"path": path, "package": pkg, "sum": hex.EncodeToString(sum[:])}}
}

type fileWorld struct {
	*testing.T
	*fileHost
	db   *storage.DB
	host *storage.Host
	now  time.Time
}

func newFileWorld(t *testing.T, files map[string]string) *fileWorld {
	t.Setenv(cryptobox.EnvVar, strings.Repeat("ab", 32))
	db, host := newInventoryTestDB(t)
	host.AgentID = "agent-files"
	return &fileWorld{T: t, db: db, host: host, now: time.Now(), fileHost: &fileHost{t: t, files: files, mode: map[string]uint32{}}}
}

func (w *fileWorld) scan() *fileintegrity.Head {
	w.Helper()
	head, err := collectFiles(context.Background(), fakePluginAgent(w.T, w.host.AgentID, w.answer), w.db, w.host, w.now)
	if err != nil {
		w.Fatal(err)
	}
	return head
}

// changes are "path change review package" of all changes, the last first.
func (w *fileWorld) changes() []string {
	w.Helper()
	list, _, err := w.db.FileIntegrity().ListVersions(context.Background(), storage.FileChangeFilter{HostID: w.host.ID})
	if err != nil {
		w.Fatal(err)
	}
	out := []string{}
	for _, v := range list {
		out = append(out, strings.TrimSpace(strings.Join([]string{v.Path, v.Change, v.Review, v.Package}, " ")))
	}
	return out
}

func (w *fileWorld) want(changes ...string) {
	w.Helper()
	if got := w.changes(); !slices.Equal(got, changes) {
		w.Errorf("changes = %q; want %q", got, changes)
	}
}

func (w *fileWorld) open() []*storage.FileVersion {
	w.Helper()
	list, err := w.db.FileIntegrity().Open(context.Background(), w.host.ID)
	if err != nil {
		w.Fatal(err)
	}
	return list
}

func TestFileIntegrity_FromBaselineToAccepted(t *testing.T) {
	ctx := context.Background()
	w := newFileWorld(t, map[string]string{"/etc/hosts": "a\n", "/etc/sudoers": "root\n", "/etc/pam.d/su": "x\n", "/etc/shadow": "root:!:1\n"})
	repo := w.db.FileIntegrity()
	w.scan()
	w.want()
	if w.read != 3 {
		t.Errorf("%d contents read, want all but shadow", w.read)
	}
	// Nothing changed: nothing is read or stored again.
	w.scan()
	w.want()
	if counts, err := repo.Counts(ctx, w.host.ID); err != nil || w.read != 3 || counts.NotReviewed != counts.Files || counts.Files < 50 {
		t.Errorf("counts = %+v, %v, read %d", counts, err, w.read)
	}

	// A file that was missing, one that changed twice, and a private one.
	w.files["/etc/ld.so.preload"] = "/tmp/x.so\n"
	w.files["/etc/sudoers"] = "root\nann\n"
	w.scan()
	w.files["/etc/sudoers"] = "root\nann\nbob\n"
	w.files["/etc/shadow"] = "root:!:2\n"
	w.scan()
	open := w.open()
	if len(open) != 3 || open[0].Path != "/etc/ld.so.preload" || open[0].Change != storage.ChangeAdded || open[1].Path != "/etc/sudoers" || open[2].Path != "/etc/shadow" {
		t.Fatalf("open = %+v", w.changes())
	}
	if s := open[2]; s.ContentHash != "" || s.State.SHA256 != "" || fileintegrity.NoContent(s) != fileintegrity.NoContentPrivate {
		t.Errorf("shadow = %+v", s)
	}
	base, err := repo.Version(ctx, w.host.ID, open[1].BaseID)
	if err != nil {
		t.Fatal(err)
	}
	content, err := repo.Content(ctx, base.ProjectID, base.ContentHash)
	if err != nil || string(content) != "root\n" {
		t.Errorf("the accepted sudoers = %q, %v", content, err)
	}
	if before, err := repo.Before(ctx, open[1]); err != nil || before.Review != storage.FileSuperseded {
		t.Errorf("before = %+v, %v", before, err)
	}

	// One is as before, another is accepted, but not an old state of it.
	delete(w.files, "/etc/ld.so.preload")
	w.scan()
	before, _ := repo.Before(ctx, open[1])
	by := storage.FileReview{By: "ann", Note: "ok", At: time.Unix(9, 0)}
	if _, err := repo.Accept(ctx, w.host.ProjectID, w.host.ID, []string{open[2].ID, before.ID}, by); !errors.Is(err, storage.ErrFileChanged) {
		t.Errorf("accept of an old state: %v", err)
	}
	if _, err := repo.Accept(ctx, w.host.ProjectID, "another", []string{open[1].ID}, by); !errors.Is(err, storage.ErrFileChanged) {
		t.Errorf("accept on another host: %v", err)
	}
	if got, err := repo.Accept(ctx, w.host.ProjectID, w.host.ID, []string{open[1].ID, open[2].ID}, by); err != nil || len(got) != 2 {
		t.Fatal(got, err)
	}
	w.scan()
	w.want("/etc/ld.so.preload removed undone", "/etc/shadow changed accepted", "/etc/sudoers changed accepted",
		"/etc/sudoers changed superseded", "/etc/ld.so.preload added undone")
	// What it was before it was accepted is a change now.
	w.files["/etc/sudoers"] = "root\n"
	w.scan()
	if open := w.open(); len(open) != 1 || open[0].Path != "/etc/sudoers" || open[0].Severity != storage.SeverityHigh {
		t.Errorf("open = %+v", w.changes())
	}
}

func TestFileIntegrity_WhatIsNotReadIsNotRemoved(t *testing.T) {
	w := newFileWorld(t, map[string]string{"/etc/pam.d/su": "x\n", "/etc/pam.d/login": "x\n", "/etc/hosts": "a\n"})
	w.scan()
	w.unread = []string{"/etc/pam.d"}
	if head := w.scan(); !head.Incomplete || len(head.Unread) != 1 {
		t.Errorf("head = %+v", head)
	}
	w.unread, w.stopped = nil, "more than 2000 files"
	w.scan()
	w.stopped = ""
	w.want()
	// Not new either: nobody knows since when it is there.
	w.files["/etc/pam.d/new"] = "x\n"
	w.scan()
	w.want()
	delete(w.files, "/etc/pam.d/su")
	w.files["/etc/pam.d/newer"] = "x\n"
	w.scan()
	if got := w.changes(); !slices.Contains(got, "/etc/pam.d/su removed open") || !slices.Contains(got, "/etc/pam.d/newer added open") || len(got) != 2 {
		t.Errorf("changes = %q", got)
	}
}

func TestFileIntegrity_PackageUpdates(t *testing.T) {
	w := newFileWorld(t, map[string]string{"/etc/pam.d/su": "1\n", "/etc/hosts": "a\n"})
	w.scan()
	w.deliver("/etc/pam.d/su", "2\n", "login")
	w.scan()
	w.want("/etc/pam.d/su changed package login")
	// Another mode is not of the package.
	w.deliver("/etc/pam.d/su", "3\n", "login")
	w.mode["/etc/pam.d/su"] = 0o666
	w.scan()
	w.want("/etc/pam.d/su changed open", "/etc/pam.d/su changed package login")
	delete(w.mode, "/etc/pam.d/su")
	w.scan() // the mode is harmless, but another one than before
	w.deliver("/etc/pam.d/new", "3\n", "login")
	w.scan()
	if got := w.changes(); got[0] != "/etc/pam.d/new added package login" || len(w.open()) != 1 {
		t.Errorf("changes = %q", got)
	}
}

func TestFileIntegrity_TheWatchListChanges(t *testing.T) {
	ctx := context.Background()
	w := newFileWorld(t, map[string]string{"/etc/hosts": "a\n", "/srv/app/conf": "x\n"})
	w.scan()
	w.files["/etc/hosts"] = "b\n"
	w.scan()
	put := func(list storage.FileWatch) {
		t.Helper()
		list.ProjectID = w.host.ProjectID
		if err := w.db.FileIntegrity().PutWatch(ctx, &list); err != nil {
			t.Fatal(err)
		}
		w.scan()
	}
	own := func(e storage.FileWatchEntry) []storage.FileWatchEntry {
		e.Path = "/srv/app"
		return []storage.FileWatchEntry{e}
	}
	put(storage.FileWatch{Disabled: []string{"/etc/hosts"}, Entries: own(storage.FileWatchEntry{Severity: "low"})})
	w.want("/etc/hosts changed unwatched")
	w.files["/srv/app/conf"] = "y\n"
	w.scan()
	if open := w.open(); len(open) != 1 || open[0].Severity != "low" {
		t.Errorf("open = %q", w.changes())
	}
	// Another severity counts at once, and to look at less is no change.
	put(storage.FileWatch{Entries: own(storage.FileWatchEntry{Severity: "high", OwnerOnly: true})})
	if open := w.open(); len(open) != 1 || open[0].Severity != "high" || !open[0].State.OwnerOnly || len(w.changes()) != 2 {
		t.Errorf("open = %q", w.changes())
	}
	w.files["/srv/app/conf"] = "z\n"
	w.scan()
	if len(w.changes()) != 2 {
		t.Errorf("only the owner counts: %q", w.changes())
	}
}

func TestFileIntegrity_AnotherServerKeyIsNoChange(t *testing.T) {
	w := newFileWorld(t, map[string]string{"/etc/hosts": "a\n", "/etc/shadow": "x\n"})
	w.scan()
	t.Setenv(cryptobox.EnvVar, strings.Repeat("cd", 32))
	w.scan()
	w.want()
	w.files["/etc/hosts"] = "b\n"
	w.scan()
	w.want("/etc/hosts changed open")
}

// The agent of v2.0.0-rc.1 does not say who owns a file. That a newer one does,
// or that the old one comes back, is no change; all else in the same scan is.
func TestFileIntegrity_AnUnknownOwnerIsNoChange(t *testing.T) {
	w := newFileWorld(t, map[string]string{"/etc/hosts": "a\n", "/etc/passwd": "x\n", "/etc/group": "x\n", "/etc/shadow": "x\n"})
	scan := func(noOwner bool, more int, last string) {
		t.Helper()
		before := len(w.changes())
		w.noOwner = noOwner
		w.scan()
		if got := w.changes(); len(got) != before+more || last != "" && got[0] != last {
			t.Fatalf("without owners %v: %q; want %d more, the last %q", noOwner, got, more, last)
		}
	}
	scan(true, 0, "")
	w.files["/etc/hosts"] = "b\n"
	w.mode["/etc/passwd"] = 0o666
	scan(false, 2, "")
	for range 2 {
		scan(true, 0, "")
		scan(false, 0, "")
	}
	// The owner changes while the old agent is there, and is noticed after it.
	w.uid = map[string]uint32{"/etc/group": 1000}
	scan(true, 0, "")
	scan(false, 1, "/etc/group changed open")
}

// A file that changes every hour keeps about one content a day.
func TestFileIntegrity_ABusyFile(t *testing.T) {
	ctx := context.Background()
	w := newFileWorld(t, map[string]string{"/etc/hosts": "0\n"})
	w.scan()
	repo := w.db.FileIntegrity()
	for i := range 80 {
		w.files["/etc/hosts"] = strings.Repeat("x", i+1)
		w.now = w.now.Add(time.Hour)
		w.scan()
	}
	var versions, contents int
	if err := w.db.QueryRowContext(ctx, `SELECT COUNT(*), COUNT(NULLIF(content_hash, '')) FROM host_file_versions WHERE path = '/etc/hosts'`).Scan(&versions, &contents); err != nil {
		t.Fatal(err)
	}
	if versions != 81 || contents < 23 || contents > 28 {
		t.Errorf("%d versions with %d contents; want 21 and then one a day", versions, contents)
	}
	if v := w.open(); len(v) != 1 || v[0].ContentHash == "" {
		t.Errorf("the last version has no content: %+v", v)
	}
	gone, err := repo.DeleteUnusedContents(ctx)
	if err != nil || gone != int64(versions-contents) {
		t.Errorf("%d contents deleted, %v", gone, err)
	}
	// Old versions go, but not the accepted and the current one.
	if _, err := repo.DeleteBefore(ctx, w.now.Add(time.Hour).Unix(), 0); err != nil {
		t.Fatal(err)
	}
	if list, _, err := repo.ListVersions(ctx, storage.FileChangeFilter{HostID: w.host.ID, Path: "/etc/hosts", Baseline: true}); err != nil || len(list) != 2 {
		t.Errorf("%d versions left, %v", len(list), err)
	}
}

// content is the stored content of v.
func (w *fileWorld) content(v *storage.FileVersion) (string, error) {
	c, err := w.db.FileIntegrity().Content(context.Background(), v.ProjectID, v.ContentHash)
	return string(c), err
}

// What one project has stored says nothing to a host of another, which could
// claim the hash of a guess and see whether its content is asked for.
func TestFileIntegrity_ContentsOfAnotherProject(t *testing.T) {
	ctx := context.Background()
	w := newFileWorld(t, map[string]string{"/etc/hosts": "password=1234\n"})
	w.scan()
	if err := w.db.Projects().Create(ctx, &storage.Project{ID: "p2", Name: "other", Slug: "other", CreatedAt: w.now, CreatedBy: "u-admin"}); err != nil {
		t.Fatal(err)
	}
	other, err := w.db.Hosts().Upsert(ctx, &storage.HostIdentity{ProjectID: "p2", MachineID: "m-b", Fingerprint: "fp-b", Hostname: "b", OS: "linux", SeenAt: w.now})
	if err != nil {
		t.Fatal(err)
	}
	other.AgentID = w.host.AgentID
	w.host = other
	w.scan()
	if w.read != 2 {
		t.Errorf("%d contents read, want one of each project", w.read)
	}
	w.scan()
	if w.read != 2 {
		t.Errorf("%d contents read, want none again", w.read)
	}
}

// The clean-up may run while a scan is being made.
func TestFileIntegrity_CleanUpDuringAScan(t *testing.T) {
	ctx := context.Background()
	w := newFileWorld(t, map[string]string{"/etc/hosts": "1\n"})
	clean := func() {
		if _, err := w.db.FileIntegrity().DeleteUnusedContents(ctx); err != nil {
			t.Error(err)
		}
	}
	w.beforeSaving = clean
	w.scan()
	w.files["/etc/hosts"] = "2\n"
	w.scan()
	if got, err := w.content(w.open()[0]); err != nil || got != "2\n" {
		t.Errorf("a content read by the scan = %q, %v", got, err)
	}

	// One that was stored when the scan began, and that nothing has.
	w.files["/etc/hosts"] = "3\n"
	w.scan()
	if _, err := w.db.ExecContext(ctx, `UPDATE host_file_versions SET content_hash = '' WHERE state LIKE ?`, "%"+hashOf("2\n")+"%"); err != nil {
		t.Fatal(err)
	}
	w.files["/etc/hosts"] = "2\n"
	w.scan()
	w.beforeSaving = nil
	if v := w.open()[0]; v.ContentHash != "" {
		if _, err := w.content(v); err != nil {
			t.Errorf("a version refers to a content that is gone: %v", err)
		}
	}
	w.scan()
	if got, err := w.content(w.open()[0]); err != nil || got != "2\n" {
		t.Errorf("after the next scan = %q, %v", got, err)
	}
}

// While a scan is stored nobody else writes, and those who wait may have all
// other connections: it must not need a second one.
func TestFileIntegrity_IsStoredWithOneConnection(t *testing.T) {
	w := newFileWorld(t, map[string]string{"/etc/hosts": "1\n"})
	w.db.LimitConnections(1)
	w.scan()
	w.deliver("/etc/pam.d/su", "1\n", "login") // its checksum is that of a stored content
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if _, err := collectFiles(ctx, fakePluginAgent(t, w.host.AgentID, w.answer), w.db, w.host, w.now); err != nil {
		t.Fatalf("the scan waits for a connection: %v", err)
	}
	w.want("/etc/pam.d/su added package login")
}

func hashOf(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

func TestFileIntegrity_NothingIsWatchedOnWindows(t *testing.T) {
	w := newFileWorld(t, nil)
	w.host.OS = "windows"
	if canAsk(storage.InventoryKindFileIntegrity, w.host.OS) {
		t.Error("it is collected on a schedule")
	}
	if _, err := collectFiles(context.Background(), nil, w.db, w.host, w.now); !errors.Is(err, ErrNotOnWindows) {
		t.Errorf("error %v, want %v", err, ErrNotOnWindows)
	}
}

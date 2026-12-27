package inventory

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/hostfacts/fileintegrity"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Watched files, on Linux only: sys-files-read looks at them, and
// sys-pkg-linux says which are as their package delivers them.
const (
	FilesPluginID      = "com.platypus.sys-files-read"
	fileScanBudget     = 60 * time.Second
	fileContentsBudget = 15 * time.Second
	fileScanPages      = 200
)

// On Windows nothing is watched: every path begins with /.
var fileIntegrityPlugins = map[string]string{"": FilesPluginID, "windows": ""}

func fileIntegritySpec() KindSpec {
	return KindSpec{
		Kind:    storage.InventoryKindFileIntegrity,
		Plugins: fileIntegrityPlugins,
		Access:  true,
		Collect: func(ctx context.Context, svc *core.AgentLinkService, db *storage.DB, host *storage.Host) ([]string, error) {
			head, err := collectFiles(ctx, svc, db, host, time.Now())
			return fileWarnings(head), err
		},
	}
}

func fileWarnings(head *fileintegrity.Head) []string {
	if head == nil {
		return nil
	}
	return statusWarnings(head.Notes(), "see File integrity")
}

// RefreshFileIntegrity scans the host's watched files and records the attempt.
func RefreshFileIntegrity(ctx context.Context, svc *core.AgentLinkService, db *storage.DB, host *storage.Host, trigger string) (*fileintegrity.Head, error) {
	head, err := collectFiles(ctx, svc, db, host, time.Now())
	recordAttempt(db, host, storage.InventoryKindFileIntegrity, trigger, err, fileWarnings(head))
	return head, err
}

// fileScan is a scan that is being made.
type fileScan struct {
	fileintegrity.Scan
	repo    *storage.FileIntegrityRepo
	project string
	ask     func(plugin, method string, req, out any) error
	// contents are those that were read just now, by SHA-256.
	contents map[string][]byte
	// stored are contents that the server had before the scan.
	stored map[string][]byte
}

func collectFiles(ctx context.Context, svc *core.AgentLinkService, db *storage.DB, host *storage.Host, now time.Time) (*fileintegrity.Head, error) {
	if host == nil || host.AgentID == "" {
		return nil, ErrNoAgent
	}
	plugin := pluginForOS(fileIntegrityPlugins, host.OS)
	if plugin == "" {
		return nil, ErrNotOnWindows
	}
	key, err := fileintegrity.NewKey()
	if err != nil {
		return nil, fmt.Errorf("the key of the server: %w", err)
	}
	s := &fileScan{
		Key: key, At: now.Unix(), Packages: map[string]fileintegrity.Delivered{},
		repo: db.FileIntegrity(), project: host.ProjectID, contents: map[string][]byte{},
		ask: func(plugin, method string, req, out any) error {
			return CallPluginJSON(ctx, svc, host.AgentID, plugin, method, req, out)
		},
	}
	watch, err := s.repo.Watch(ctx, host.ProjectID)
	if err != nil {
		return nil, err
	}
	s.Entries = fileintegrity.Entries(watch)
	if err := s.look(plugin); err != nil {
		return nil, err
	}
	if err := s.readContents(ctx); err != nil {
		return nil, err
	}
	known, err := s.repo.Files(ctx, host.ID)
	if err != nil {
		return nil, err
	}
	changed := s.NewStates(known)
	s.askPackages(changed)
	if err := s.readStored(ctx, changed); err != nil {
		return nil, err
	}
	return s.save(ctx, host)
}

// look asks for the state of all files.
func (s *fileScan) look(plugin string) error {
	type entry struct {
		Path    string   `json:"path"`
		Exclude []string `json:"exclude"`
		Content bool     `json:"content"`
	}
	entries := make([]entry, len(s.Entries))
	for i, e := range s.Entries {
		entries[i] = entry{e.Path, e.Exclude, !e.OwnerOnly}
	}
	stopped, err := walkPages("", fileScanPages, fileScanBudget, func(cursor string) (string, bool, error) {
		var page filePage
		err := s.ask(plugin, "hash_files", map[string]any{"entries": entries, "cursor": cursor, "max_bytes": pageMaxBytes}, &page)
		s.Files = append(s.Files, page.Items...)
		s.Stopped = page.Stopped
		return page.NextCursor, page.Done, err
	})
	if stopped != "" {
		s.Stopped = stopped
	}
	return err
}

type filePage struct {
	Items      []*fileintegrity.Seen `json:"items"`
	NextCursor string                `json:"next_cursor"`
	Done       bool                  `json:"done"`
	Stopped    string                `json:"stopped"`
}

// readContents gets the contents that the server does not have. The
// state of such a file is then that of the second look, which the content came
// with. What it does not get, the next scan asks for again.
func (s *fileScan) readContents(ctx context.Context) error {
	byPath, paths, err := s.withoutContent(ctx)
	if err != nil {
		return err
	}
	for start := time.Now(); len(paths) > 0 && time.Since(start) < fileContentsBudget; {
		var page filePage
		if err := s.ask(FilesPluginID, "file_contents", map[string]any{"paths": paths, "max_bytes": pageMaxBytes}, &page); err != nil {
			return err
		}
		if len(page.Items) == 0 || len(page.Items) > len(paths) {
			break
		}
		paths = paths[len(page.Items):]
		s.keep(byPath, page.Items)
	}
	return nil
}

// withoutContent notes which contents are stored, and returns the paths of the
// others and where in Files each file is.
func (s *fileScan) withoutContent(ctx context.Context) (byPath map[string]int, paths []string, err error) {
	byPath = map[string]int{}
	for i, f := range s.Files {
		if hasContent(f) {
			byPath[f.Path] = i
		}
	}
	if s.Stored, err = s.repo.KnownContents(ctx, s.project, s.hashes()); err != nil {
		return nil, nil, err
	}
	for _, f := range s.Files {
		if i, ok := byPath[f.Path]; ok && s.Files[i] == f && !s.Stored[f.SHA256] {
			paths = append(paths, f.Path)
		}
	}
	return byPath, paths, nil
}

func hasContent(f *fileintegrity.Seen) bool {
	return f.Error == "" && f.Private == "" && f.SHA256 != "" && f.Size <= fileintegrity.MaxContent
}

// hashes are those of the contents that may be kept, each once.
func (s *fileScan) hashes() []string {
	var out []string
	for _, f := range s.Files {
		if hasContent(f) {
			out = append(out, f.SHA256)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// keep takes the contents of a page, which are stored with the scan. The agent may be wrong or lie, so what
// does not fit its checksum is no content.
func (s *fileScan) keep(byPath map[string]int, items []*fileintegrity.Seen) {
	for _, f := range items {
		i, ok := byPath[f.Path]
		if !ok || f.Error != "" {
			continue
		}
		s.Files[i] = f
		if f.Content == nil || f.Private != "" {
			continue
		}
		content, err := base64.StdEncoding.DecodeString(*f.Content)
		f.Content = nil
		if sum := sha256.Sum256(content); err != nil || len(content) > fileintegrity.MaxContent || hex.EncodeToString(sum[:]) != f.SHA256 {
			continue
		}
		s.contents[f.SHA256] = content
	}
}

// askPackages asks the package manager about the files that are new or
// changed. Without an answer all of them are open changes, and the scan says
// why.
func (s *fileScan) askPackages(changed []*fileintegrity.Seen) {
	var paths []string
	for _, f := range changed {
		if f.Type == storage.FileTypeFile && f.SHA256 != "" {
			paths = append(paths, f.Path)
		}
	}
	if len(paths) == 0 {
		return
	}
	var got struct {
		Manager string                    `json:"manager"`
		Unknown string                    `json:"unknown"`
		Files   []fileintegrity.Delivered `json:"files"`
	}
	if err := s.ask(packagesPluginID, "config_checksums", map[string]any{"paths": paths}, &got); err != nil {
		got.Unknown = err.Error()
	}
	s.PackagesUnknown = got.Unknown
	for _, d := range got.Files {
		if d.Package == "" {
			d.Package = got.Manager
		}
		s.Packages[d.Path] = d
	}
}

// readStored gets the stored contents that are compared with the checksums of
// packages. One by one during the scan, they would hold up every other write.
func (s *fileScan) readStored(ctx context.Context, changed []*fileintegrity.Seen) (err error) {
	var hashes []string
	for _, f := range changed {
		if _, ok := s.Packages[f.Path]; ok && s.contents[f.SHA256] == nil && s.Stored[f.SHA256] {
			hashes = append(hashes, f.SHA256)
		}
	}
	slices.Sort(hashes)
	s.stored, err = s.repo.Contents(ctx, s.project, slices.Compact(hashes))
	return err
}

// contentsIn finds the contents of the scan, and those that tx sees stored.
func (s *fileScan) contentsIn(ctx context.Context, tx *storage.FileScanTx) func(sha string) []byte {
	return func(sha string) []byte {
		if c, ok := s.contents[sha]; ok {
			return c
		}
		if c, ok := s.stored[sha]; ok {
			return c
		}
		c, err := tx.Content(ctx, s.project, sha)
		if err != nil {
			return nil
		}
		return c
	}
}

func (s *fileScan) save(ctx context.Context, host *storage.Host) (*fileintegrity.Head, error) {
	var head *fileintegrity.Head
	err := s.repo.Scan(ctx, host.ID, func(tx *storage.FileScanTx, last *storage.HostSnapshot, files []*storage.WatchedFile) (*storage.FileScan, error) {
		var old *fileintegrity.Head
		if last != nil {
			old = &fileintegrity.Head{}
			if err := json.Unmarshal(last.Payload, old); err != nil {
				return nil, fmt.Errorf("the last scan: %w", err)
			}
			old.CollectedAtUnix = last.CollectedAtUnix
		}
		recent := func(path string, since int64) ([]*storage.FileVersion, error) {
			return tx.Recent(ctx, host.ID, path, since)
		}
		// What was stored before may be gone.
		var err error
		if s.Stored, err = tx.KnownContents(ctx, s.project, s.hashes()); err != nil {
			return nil, err
		}
		for sha := range s.contents {
			s.Stored[sha] = true
		}
		s.Contents = s.contentsIn(ctx, tx)
		var scan *storage.FileScan
		if head, scan, err = s.Compare(old, files, recent); err != nil {
			return nil, err
		}
		for _, v := range scan.Versions {
			v.HostID, v.ProjectID = host.ID, host.ProjectID
		}
		scan.Contents = s.contents
		undated := *head
		undated.CollectedAtUnix = 0
		scan.Head, err = auditSnapshot(host, head.CollectedAtUnix, head, &undated)
		return scan, err
	})
	return head, err
}

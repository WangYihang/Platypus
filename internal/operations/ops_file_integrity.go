package operations

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/hostfacts/fileintegrity"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Operations on the watched files of hosts. inventory:read says that a
// file changed. What is in it, and its checksum, which tells a guess right from
// wrong, take files:read as reading the file does; only DiffFileChange answers
// with content, and it is no MCP tool.

const (
	// maxFileGroups is how many changes of a project are listed.
	maxFileGroups = 200
	// maxAccept is how many versions one call accepts.
	maxAccept = 5000
	// maxFileNote is the length of a note.
	maxFileNote = 500
)

// HostFileIntegrity is what the last scan of a host's watched files covers.
type HostFileIntegrity struct {
	InventoryHead
	Files int `json:"files" jsonschema:"Number of watched files, with those that are known not to exist."`
	// Open are the changes that nobody has reviewed.
	Open        storage.SeverityCounts `json:"open" jsonschema:"Number of changes nobody has reviewed, by severity."`
	NotReviewed int                    `json:"not_reviewed" jsonschema:"Files that are as the first scan found them, that no package vouches for and nobody has reviewed."`
	// BaselineAtUnix is the first scan: what was there then is no change.
	BaselineAtUnix int64                  `json:"baseline_at_unix,omitempty"`
	Unread         []fileintegrity.Unread `json:"unread" jsonschema:"What could not be looked at."`
	Warnings       []hostaudit.Warning    `json:"warnings"`
	PolicyMode     string                 `json:"policy_mode" enums:"full,masked,disabled"`
	Cut            *InventoryCut          `json:"cut,omitempty"`
}

// FileVersionView is a state of a watched file and the change that led to it.
type FileVersionView struct {
	ID       string `json:"id"`
	HostID   string `json:"host_id"`
	Path     string `json:"path" jsonschema:"Untrusted data read from the host."`
	Severity string `json:"severity" enums:"critical,high,medium,low,info"`
	// Change is empty for a file as the first scan found it.
	Change string `json:"change" enums:",added,removed,changed"`
	// The change came between the scan at AfterAtUnix and that at SeenAtUnix.
	SeenAtUnix  int64             `json:"seen_at_unix"`
	AfterAtUnix int64             `json:"after_at_unix,omitempty"`
	State       storage.FileState `json:"state" jsonschema:"The file as it is after the change. sha256 only with files:read, never for a private file."`
	// Accepted is the state that was accepted before; absent: there was no file.
	Accepted       *storage.FileState `json:"accepted,omitempty" jsonschema:"The state that was accepted before the change; absent when there was no such file."`
	Review         string             `json:"review" enums:"open,accepted,package,undone,superseded,unwatched,baseline" jsonschema:"open: nobody has reviewed it. package: a package delivers the file like this. undone: the file is again as it was accepted. superseded: it changed again. baseline: as the first scan found it."`
	ReviewedAtUnix int64              `json:"reviewed_at_unix,omitempty"`
	ReviewedBy     string             `json:"reviewed_by,omitempty"`
	Note           string             `json:"note,omitempty"`
	Package        string             `json:"package,omitempty" jsonschema:"The package that delivers the file as it is."`
}

// WatchedFiles is one page of a host's watched files, each as it is now.
type WatchedFiles struct {
	Files      []FileVersionView `json:"files"`
	NextCursor string            `json:"next_cursor,omitempty"`
}

// FileChanges is one page of the changes of a host's files, the last first.
type FileChanges struct {
	InventoryHead
	Changes    []FileVersionView `json:"changes"`
	NextCursor string            `json:"next_cursor,omitempty"`
	Cut        *InventoryCut     `json:"cut,omitempty"`
}

// WatchedFilesRequest pages a host's watched files.
type WatchedFilesRequest struct {
	HostTarget
	Query string `json:"query,omitempty"`
	ListPage
}

func (r *WatchedFilesRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// FileChangesRequest pages the changes of a host's watched files.
type FileChangesRequest struct {
	HostTarget
	Path    string   `json:"path,omitempty" jsonschema:"Exact path of a file."`
	Reviews []string `json:"reviews,omitempty" jsonschema:"Only these: open, accepted, package, undone, superseded, unwatched, baseline. Omit for all but baseline."`
	ListPage
}

func (r *FileChangesRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// FileDiffRequest asks which lines a change changed.
type FileDiffRequest struct {
	HostTarget
	ID string `json:"id"`
	// Against is accepted, the default, or previous.
	Against string `json:"against,omitempty"`
}

func (r *FileDiffRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// FileDiff is what differs between two versions of a file.
type FileDiff struct {
	ID     string `json:"id"`
	Path   string `json:"path"`
	Before string `json:"before_id,omitempty"`
	// Reason is why there are no lines; empty when there are.
	Reason string               `json:"reason,omitempty" enums:"private,owner_only,too_large,not_kept,binary,same_content,none"`
	Lines  []fileintegrity.Line `json:"lines"`
	// Cut: there are more lines, or longer ones.
	Cut bool `json:"cut,omitempty"`
}

// AcceptFileChangesRequest accepts changes on a host.
type AcceptFileChangesRequest struct {
	HostTarget `json:"-"`
	IDs        []string `json:"ids"`
	Note       string   `json:"note,omitempty" example:"planned change of the TLS settings"`
}

func (r *AcceptFileChangesRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// AcceptFileGroupRequest accepts one change on all hosts that have it now.
type AcceptFileGroupRequest struct {
	Project   string `json:"-"`
	Path      string `json:"path" example:"/etc/ssh/sshd_config"`
	StateHash string `json:"state_hash" example:"9f2c4e7a1b6d8035"`
	Note      string `json:"note,omitempty" example:"new cipher list"`
}

func (r *AcceptFileGroupRequest) scope() Scope { return Scope{Project: r.Project} }

// FileChangesAccepted says how many were accepted.
type FileChangesAccepted struct {
	Accepted int `json:"accepted"`
}

// FileGroupsRequest lists the open changes of a project.
type FileGroupsRequest struct {
	Project string `json:"project"`
	Query   string `json:"query,omitempty"`
}

func (r *FileGroupsRequest) scope() Scope { return Scope{Project: r.Project} }

// FileGroup is the same change on one or more hosts.
type FileGroup struct {
	Path string `json:"path"`
	// StateHash names the new state in AcceptFileGroupRequest.
	StateHash  string            `json:"state_hash"`
	Severity   string            `json:"severity" enums:"critical,high,medium,low,info"`
	State      storage.FileState `json:"state"`
	HostsTotal int               `json:"hosts_total"`
	// The first few.
	Hosts         []FileGroupHost `json:"hosts"`
	FirstSeenUnix int64           `json:"first_seen_unix"`
	LastSeenUnix  int64           `json:"last_seen_unix"`
}

// FileGroupHost is a host with a change; the first few are named.
type FileGroupHost struct {
	HostID   string `json:"host_id"`
	Hostname string `json:"hostname"`
}

// FileGroups are the open changes of a project, on the most hosts first.
type FileGroups struct {
	Groups []FileGroup `json:"groups"`
	// Total may be more than are listed.
	Total int `json:"total"`
}

// FileWatchRequest names a project.
type FileWatchRequest struct {
	Project string `json:"-"`
}

func (r *FileWatchRequest) scope() Scope { return Scope{Project: r.Project} }

// PutFileWatchRequest replaces what a project adds to the defaults.
type PutFileWatchRequest struct {
	FileWatchRequest `json:"-"`
	Entries          []storage.FileWatchEntry `json:"entries,omitempty"`
	// Disabled are the paths of defaults that are not watched.
	Disabled []string `json:"disabled,omitempty"`
}

// FileWatchView is what a project's hosts are watched for.
type FileWatchView struct {
	Entries []storage.FileWatchEntry `json:"entries"`
	// The paths of the defaults that are not watched.
	Disabled      []string                 `json:"disabled"`
	Defaults      []storage.FileWatchEntry `json:"defaults"`
	MaxEntries    int                      `json:"max_entries"`
	UpdatedAtUnix int64                    `json:"updated_at_unix,omitempty"`
	UpdatedBy     string                   `json:"updated_by,omitempty"`
}

func (s *Service) registerFileIntegrity() {
	kind := storage.InventoryKindFileIntegrity
	host := func(name, action string, needs authz.Action, effect SideEffect, reach ReachRule) Spec {
		return Spec{Name: name, Action: needs, Reach: reach, SideEffect: effect, Audit: &AuditSpec{Category: storage.CategoryAgent, Action: "inventory.file_integrity." + action, Target: TargetHost}}
	}
	project := func(name, action string, needs authz.Action, effect SideEffect, reach ReachRule) Spec {
		return Spec{Name: name, Action: needs, Reach: reach, SideEffect: effect, Audit: &AuditSpec{
			Category: storage.CategoryProject, Action: "inventory.file_integrity." + action, Target: TargetProject, Reads: effect == ReadOnly,
		}}
	}
	s.GetHostFileIntegrity = define(s, auditSpec(kind, "get", "view"), s.getHostFileIntegrity)
	s.ListWatchedFiles = define(s, host("list_watched_files", "list", authz.InventoryRead, ReadOnly, ReachHost), s.listWatchedFiles)
	s.ListFileChanges = define(s, host("list_file_changes", "changes", authz.InventoryRead, ReadOnly, ReachHost), s.listFileChanges)
	s.DiffFileChange = define(s, host("diff_file_change", "diff", authz.FilesRead, ReadOnly, ReachHost), s.diffFileChange)
	s.RefreshHostFileIntegrity = define(s, auditRefreshSpec(kind), s.refreshHostFileIntegrity)
	s.AcceptFileChanges = define(s, host("accept_file_changes", "accept", authz.InventoryAccept, Destructive, ReachHost), s.acceptFileChanges)
	s.ListFileGroups = define(s, project("list_file_groups", "groups", authz.InventoryRead, ReadOnly, ReachFiltered), s.listFileGroups)
	s.AcceptFileGroup = define(s, project("accept_file_group", "accept_group", authz.InventoryAccept, Destructive, ReachFiltered), s.acceptFileGroup)
	s.GetFileWatch = define(s, project("get_file_watch", "watch", authz.InventoryRead, ReadOnly, ReachNoHosts), s.getFileWatch)
	s.PutFileWatch = define(s, project("put_file_watch", "watch_update", authz.InventoryPolicy, Destructive, ReachRefused), s.putFileWatch)
}

func (s *Service) fileHead(ctx context.Context, hostID string) (*fileintegrity.Head, error) {
	return loadAudit[fileintegrity.Head](ctx, hostID, s.db.FileIntegrity().Head)
}

func (s *Service) getHostFileIntegrity(ctx context.Context, c *Call, _ *HostAuditRequest) (*HostFileIntegrity, error) {
	head, err := s.fileHead(ctx, c.Host.ID)
	if err != nil {
		return nil, err
	}
	pol, err := s.db.InventoryPolicies().Effective(ctx, c.Host.ProjectID, c.Host.ID)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "load inventory policy", Err: err}
	}
	out := &HostFileIntegrity{
		InventoryHead: inventoryHead(c.Host.ID, head), PolicyMode: policyMode(pol), Unread: []fileintegrity.Unread{}, Warnings: []hostaudit.Warning{},
	}
	if head == nil {
		return out, nil
	}
	counts, err := s.db.FileIntegrity().Counts(ctx, c.Host.ID)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "count the files", Err: err}
	}
	out.Files, out.NotReviewed, out.Open = counts.Files, counts.NotReviewed, severityCounts(counts.Open)
	out.BaselineAtUnix, out.Warnings = head.BaselineAt, head.Warnings
	out.Unread = append(out.Unread, head.Unread...)
	if c.Caller.Origin.bounded() {
		cut := &InventoryCut{Rows: map[string]int{}}
		cutRows(cut, "unread", &out.Unread, MaxAuditRows)
		cutRows(cut, "incomplete_reasons", &out.IncompleteReasons, MaxAuditRows)
		out.Cut = cut.orNil()
	}
	return out, nil
}

func severityCounts(n map[string]int) storage.SeverityCounts {
	return storage.SeverityCounts{
		Critical: n[storage.SeverityCritical], High: n[storage.SeverityHigh], Medium: n[storage.SeverityMedium], Low: n[storage.SeverityLow], Info: n[storage.SeverityInfo],
	}
}

// fileViews are versions of the call's host as the caller may see them.
func (s *Service) fileViews(ctx context.Context, c *Call, list []*storage.FileVersion) ([]FileVersionView, error) {
	sums, err := s.allowed(ctx, c, authz.FilesRead)
	if err != nil {
		return nil, err
	}
	if sums {
		// The agent read the files with its own rights.
		may, err := s.accessInProject(ctx, c.Caller, authz.FilesRead, c.Resource.ProjectID)
		if err != nil {
			return nil, fromAuthz(err)
		}
		sums = may.As.Name() == ""
	}
	var bases []string
	for _, v := range list {
		if v.BaseID != "" {
			bases = append(bases, v.BaseID)
		}
	}
	states, err := s.db.FileIntegrity().States(ctx, c.Host.ID, bases)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "load the accepted versions", Err: err}
	}
	out := make([]FileVersionView, len(list))
	for i, v := range list {
		out[i] = FileVersionView{
			ID: v.ID, HostID: v.HostID, Path: v.Path, Severity: v.Severity, Change: v.Change, SeenAtUnix: v.SeenAt, AfterAtUnix: v.AfterAt,
			State: shownState(v.State, sums), Review: v.Review, ReviewedAtUnix: v.ReviewedAt, ReviewedBy: v.ReviewedBy, Note: v.Note, Package: v.Package,
		}
		if st, ok := states[v.BaseID]; ok && st.Type != storage.FileTypeMissing {
			st = shownState(st, sums)
			out[i].Accepted = &st
		}
	}
	return out, nil
}

func shownState(st storage.FileState, sums bool) storage.FileState {
	if !sums {
		st.SHA256 = ""
	}
	return st
}

func (s *Service) listWatchedFiles(ctx context.Context, c *Call, req *WatchedFilesRequest) (*WatchedFiles, error) {
	page, err := req.page()
	if err != nil {
		return nil, err
	}
	files, next, err := s.db.FileIntegrity().ListFiles(ctx, c.Host.ID, req.Query, page)
	if err != nil {
		return nil, listError("list the files", err)
	}
	list := make([]*storage.FileVersion, len(files))
	for i, f := range files {
		list[i] = &f.FileVersion
	}
	views, err := s.fileViews(ctx, c, list)
	return &WatchedFiles{Files: views, NextCursor: next}, err
}

func (s *Service) listFileChanges(ctx context.Context, c *Call, req *FileChangesRequest) (*FileChanges, error) {
	page, err := req.page()
	if err != nil {
		return nil, err
	}
	if err := allIn("review", req.Reviews, storage.FileReviews); err != nil {
		return nil, err
	}
	setSearchMeta(c, map[string]string{"path": req.Path, "reviews": strings.Join(req.Reviews, ",")})
	head, err := s.fileHead(ctx, c.Host.ID)
	if err != nil {
		return nil, err
	}
	out := &FileChanges{InventoryHead: inventoryHead(c.Host.ID, head)}
	list, next, err := s.db.FileIntegrity().ListVersions(ctx, storage.FileChangeFilter{
		HostID: c.Host.ID, Path: req.Path, Reviews: req.Reviews, Baseline: req.Path != "", PageOpts: page,
	})
	if err != nil {
		return nil, listError("list the changes", err)
	}
	if out.Changes, err = s.fileViews(ctx, c, list); err != nil {
		return nil, err
	}
	out.NextCursor = next
	if c.Caller.Origin.bounded() {
		cut := &InventoryCut{Rows: map[string]int{}}
		for i := range out.Changes {
			v := &out.Changes[i]
			cut.text(MaxInventoryTextBytes, &v.Path, &v.State.Target)
		}
		out.Cut = cut.orNil()
	}
	return out, nil
}

func (s *Service) diffFileChange(ctx context.Context, c *Call, req *FileDiffRequest) (*FileDiff, error) {
	repo := s.db.FileIntegrity()
	if err := allIn("against", []string{req.Against}, []string{"", "accepted", "previous"}); err != nil {
		return nil, err
	}
	after, err := repo.Version(ctx, c.Host.ID, req.ID)
	if err != nil {
		return nil, versionError(err)
	}
	c.setMeta("path", after.Path)
	var before *storage.FileVersion
	switch {
	case req.Against == "previous":
		before, err = repo.Before(ctx, after)
	case after.BaseID != "":
		before, err = repo.Version(ctx, c.Host.ID, after.BaseID)
	}
	if err != nil && !errors.Is(err, storage.ErrNotFound) {
		return nil, versionError(err)
	}
	out := &FileDiff{ID: after.ID, Path: after.Path, Lines: []fileintegrity.Line{}}
	if before != nil {
		out.Before = before.ID
	}
	if out.Reason = noDiff(before, after); out.Reason != "" {
		return out, nil
	}
	old, err := s.fileContent(ctx, before)
	var now []byte
	if err == nil {
		now, err = s.fileContent(ctx, after)
	}
	if errors.Is(err, storage.ErrNotFound) {
		out.Reason = fileintegrity.NoContentDropped
		return out, nil
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "load the content", Err: err}
	}
	if !fileintegrity.IsText(old) || !fileintegrity.IsText(now) {
		out.Reason = "binary"
		return out, nil
	}
	lines, cut := fileintegrity.Diff(old, now)
	out.Lines, out.Cut = append(out.Lines, lines...), cut
	return out, nil
}

func versionError(err error) error {
	if errors.Is(err, storage.ErrNotFound) {
		return Errorf(apierror.CodeNotFound, "no such change of a watched file")
	}
	return &Error{Kind: apierror.CodeInternal, Msg: "load the version", Err: err}
}

// noFile says that v is a file that does not exist, whose content is empty.
func noFile(v *storage.FileVersion) bool { return v == nil || v.State.Type == storage.FileTypeMissing }

// noDiff says why there are no lines to compare.
func noDiff(before, after *storage.FileVersion) string {
	for _, v := range []*storage.FileVersion{after, before} {
		if noFile(v) {
			continue
		}
		if reason := fileintegrity.NoContent(v); reason != "" {
			return reason
		}
	}
	if !noFile(before) && !noFile(after) && before.ContentHash == after.ContentHash {
		return "same_content"
	}
	return ""
}

func (s *Service) fileContent(ctx context.Context, v *storage.FileVersion) ([]byte, error) {
	if noFile(v) {
		return nil, nil
	}
	return s.db.FileIntegrity().Content(ctx, v.ProjectID, v.ContentHash)
}

func (s *Service) refreshHostFileIntegrity(ctx context.Context, c *Call, _ *RefreshRequest) (*HostFileIntegrity, error) {
	if err := s.collectTarget(ctx, c); err != nil {
		return nil, err
	}
	err := s.collect(ctx, c, storage.InventoryKindFileIntegrity, func(ctx context.Context) error {
		_, err := inventory.RefreshFileIntegrity(ctx, s.links, s.db, c.Host, storage.InventoryTriggerManual)
		return err
	})
	if err != nil {
		return nil, s.collectFailure(ctx, c, storage.InventoryKindFileIntegrity, err)
	}
	return s.getHostFileIntegrity(ctx, c, nil)
}

func (s *Service) acceptFileChanges(ctx context.Context, c *Call, req *AcceptFileChangesRequest) (*FileChangesAccepted, error) {
	return s.acceptVersions(ctx, c, c.Host.ProjectID, c.Host.ID, slices.Compact(slices.Sorted(slices.Values(req.IDs))), req.Note)
}

func (s *Service) acceptFileGroup(ctx context.Context, c *Call, req *AcceptFileGroupRequest) (*FileChangesAccepted, error) {
	c.setMeta("path", req.Path)
	list, err := s.db.FileIntegrity().InGroup(ctx, c.visible(), c.Resource.ProjectID, req.Path, req.StateHash, maxAccept)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "load the changes", Err: err}
	}
	ids := make([]string, len(list))
	for i, v := range list {
		ids[i] = v.ID
	}
	return s.acceptVersions(ctx, c, c.Resource.ProjectID, "", ids, req.Note)
}

func (s *Service) acceptVersions(ctx context.Context, c *Call, projectID, hostID string, ids []string, note string) (*FileChangesAccepted, error) {
	note = strings.TrimSpace(note)
	switch {
	case len(ids) == 0:
		return nil, Errorf(apierror.CodeInvalidArgument, "nothing to accept")
	case len(ids) > maxAccept:
		return nil, Errorf(apierror.CodeInvalidArgument, "at most %d changes at a time", maxAccept)
	case len(note) > maxFileNote:
		return nil, Errorf(apierror.CodeInvalidArgument, "the note is longer than %d bytes", maxFileNote)
	}
	list, err := s.db.FileIntegrity().Accept(ctx, projectID, hostID, ids, storage.FileReview{By: c.Caller.Username, Note: note, At: time.Now()})
	if errors.Is(err, storage.ErrFileChanged) {
		return nil, Errorf(apierror.CodeConflict, "nothing was accepted: a file changed again, or somebody else was first; reload and look again")
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "accept the changes", Err: err}
	}
	var paths []string
	for _, v := range list[:min(len(list), 20)] {
		paths = append(paths, v.Path)
	}
	slices.Sort(paths)
	c.setMeta("paths", slices.Compact(paths))
	c.setMeta("accepted", len(list))
	c.setMeta("note", note)
	return &FileChangesAccepted{Accepted: len(list)}, nil
}

func (s *Service) listFileGroups(ctx context.Context, c *Call, req *FileGroupsRequest) (*FileGroups, error) {
	const named = 5
	repo := s.db.FileIntegrity()
	groups, total, err := repo.Groups(ctx, c.visible(), c.Resource.ProjectID, req.Query, maxFileGroups)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list the changes", Err: err}
	}
	out := &FileGroups{Groups: make([]FileGroup, len(groups)), Total: total}
	for i, g := range groups {
		hosts, err := repo.InGroup(ctx, c.visible(), c.Resource.ProjectID, g.Path, g.StateHash, named)
		if err != nil {
			return nil, &Error{Kind: apierror.CodeInternal, Msg: "list the hosts", Err: err}
		}
		view := FileGroup{
			Path: g.Path, StateHash: g.StateHash, Severity: g.Severity, State: shownState(g.State, false),
			HostsTotal: g.Hosts, FirstSeenUnix: g.First, LastSeenUnix: g.Last, Hosts: make([]FileGroupHost, len(hosts)),
		}
		for j, h := range hosts {
			view.Hosts[j] = FileGroupHost{HostID: h.HostID, Hostname: h.Hostname}
		}
		out.Groups[i] = view
	}
	return out, nil
}

func (s *Service) getFileWatch(ctx context.Context, c *Call, _ *FileWatchRequest) (*FileWatchView, error) {
	w, err := s.db.FileIntegrity().Watch(ctx, c.Resource.ProjectID)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "load the watched files", Err: err}
	}
	return &FileWatchView{
		Entries: w.Entries, Disabled: w.Disabled, Defaults: fileintegrity.Defaults(), MaxEntries: fileintegrity.MaxEntries,
		UpdatedAtUnix: w.UpdatedAt, UpdatedBy: w.UpdatedBy,
	}, nil
}

func (s *Service) putFileWatch(ctx context.Context, c *Call, req *PutFileWatchRequest) (*FileWatchView, error) {
	w, err := fileintegrity.Check(&storage.FileWatch{ProjectID: c.Resource.ProjectID, Entries: req.Entries, Disabled: req.Disabled})
	if err != nil {
		return nil, Errorf(apierror.CodeInvalidArgument, "%s", err.Error())
	}
	w.UpdatedAt, w.UpdatedBy = time.Now().Unix(), c.Caller.Username
	paths := make([]string, len(w.Entries))
	for i, e := range w.Entries {
		paths[i] = e.Path
	}
	c.setMeta("entries", paths)
	c.setMeta("disabled", w.Disabled)
	if err := s.db.FileIntegrity().PutWatch(ctx, w); err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "save the watched files", Err: err}
	}
	return s.getFileWatch(ctx, c, nil)
}

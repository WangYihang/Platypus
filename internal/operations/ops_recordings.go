package operations

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/objstore"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Terminal recordings (#441 batch 6): a project's recorded shell
// sessions, their metadata and their asciinema casts in the object
// store. A recording must belong to the project it is reached through
// (authz's ownership check): one of another project reads as "not
// found".

// ErrRecordingFileRemoved is wrapped by the error of a cast read whose
// object is gone from the store (HTTP: 410).
var ErrRecordingFileRemoved = errors.New("recording file removed")

// Recording page bounds: the default and the largest page.
const (
	recordingPageDefault = 24
	recordingPageMax     = 200
)

// ListRecordingsRequest lists a project's recordings, newest first,
// with optional filters. Limit and Cursor are as the query string
// gives them.
type ListRecordingsRequest struct {
	Project string `json:"project"`
	HostID  string `json:"host_id,omitempty"`
	UserID  string `json:"user_id,omitempty"`
	AgentID string `json:"agent_id,omitempty"`
	Status  string `json:"status,omitempty"`
	Q       string `json:"q,omitempty" jsonschema:"Free text matched against title, shell, host and agent."`
	// Limit is the page size (default 24, at most 200); a value that
	// is not a positive integer means the default.
	Limit string `json:"limit,omitempty"`
	// Cursor is next_cursor of the previous page (RFC 3339 with
	// nanoseconds).
	Cursor string `json:"cursor,omitempty"`
}

func (r *ListRecordingsRequest) scope() Scope { return Scope{Project: r.Project} }

// RecordingRequest names one recording of a project.
type RecordingRequest struct {
	Project string `json:"project"`
	ID      string `json:"id"`
}

func (r *RecordingRequest) scope() Scope {
	return Scope{Project: r.Project, Object: &ObjectRef{Kind: ObjectRecording, ID: r.ID}}
}

// UpdateRecordingRequest changes a recording's editable fields. Only
// the title is editable; nil leaves it as it is.
type UpdateRecordingRequest struct {
	RecordingRequest
	Title *string `json:"title,omitempty"`
}

// RecordingView is a recording as clients see it, with the host's
// alias and hostname and the user's name resolved.
type RecordingView struct {
	ID           string     `json:"id"`
	ProjectID    string     `json:"project_id"`
	HostID       string     `json:"host_id"`
	HostAlias    string     `json:"host_alias,omitempty"`
	HostHostname string     `json:"host_hostname,omitempty"`
	AgentID      string     `json:"agent_id,omitempty"`
	UserID       string     `json:"user_id,omitempty"`
	Username     string     `json:"username,omitempty"`
	Cols         int        `json:"cols"`
	Rows         int        `json:"rows"`
	Shell        string     `json:"shell,omitempty"`
	Title        string     `json:"title,omitempty"`
	SizeBytes    int64      `json:"size_bytes"`
	DurationMs   int64      `json:"duration_ms"`
	FrameCount   int64      `json:"frame_count"`
	Status       string     `json:"status"`
	ErrorMessage string     `json:"error_message,omitempty"`
	StartedAt    time.Time  `json:"started_at"`
	EndedAt      *time.Time `json:"ended_at,omitempty"`
	// Summary is the LLM-generated one-liner, absent when the project
	// has not opted in, the call failed or it has not run yet.
	Summary string `json:"summary,omitempty"`
}

// RecordingPage is a page of recordings. Total counts every recording
// matching the filters; NextCursor is "" on the last page.
type RecordingPage struct {
	Items      []RecordingView `json:"items"`
	Total      int             `json:"total"`
	NextCursor string          `json:"next_cursor,omitempty"`
	// RecordingEnabled is false when new terminal sessions are not
	// recorded (turned off in Settings, or no store) (#519).
	RecordingEnabled bool `json:"recording_enabled"`
	// RetentionDays is how many days finished recordings are kept
	// before they are deleted; 0 keeps them forever (#519).
	RetentionDays int `json:"retention_days"`
}

// RecordingCast is an authorized handle on a finished recording's
// cast in the object store.
type RecordingCast struct {
	Recording *storage.TerminalRecording
	// Info is the stored object's size and modification time.
	Info  objstore.Info
	store objstore.Store
	key   string
}

// Filename is the name the cast downloads as.
func (r *RecordingCast) Filename() string { return castFilename(r.Recording) }

// Reader returns a seekable reader of the cast; each read is one
// (ranged) read of the store.
func (r *RecordingCast) Reader(ctx context.Context) *objstore.ReadSeeker {
	return objstore.NewReadSeeker(ctx, r.store, r.key, r.Info.Size)
}

// RecordingURL is a presigned download URL of a recording's cast.
type RecordingURL struct {
	URL       string    `json:"url"`
	ExpiresAt time.Time `json:"expires_at"`
}

func castFilename(rec *storage.TerminalRecording) string {
	return fmt.Sprintf("recording-%s.cast", rec.ID)
}

func (s *Service) registerRecordings() {
	s.ListRecordings = define(s, Spec{
		Name: "list_recordings", Action: authz.RecordingsRead,
	}, s.listRecordings)
	s.GetRecording = define(s, Spec{
		Name: "get_recording", Action: authz.RecordingsRead,
	}, s.getRecording)
	s.OpenRecordingCast = define(s, Spec{
		Name: "open_recording_cast", Action: authz.RecordingsRead,
	}, s.openRecordingCast)
	s.RecordingDownloadURL = define(s, Spec{
		Name: "recording_download_url", Action: authz.RecordingsRead,
	}, s.recordingDownloadURL)
	s.UpdateRecording = define(s, Spec{
		Name: "update_recording", Action: authz.RecordingsManage, SideEffect: Destructive,
		Audit: recordingAudit("recording.update"),
	}, s.updateRecording)
	s.DeleteRecording = define(s, Spec{
		Name: "delete_recording", Action: authz.RecordingsManage, SideEffect: Destructive,
		Audit: recordingAudit("recording.delete"),
	}, s.deleteRecording)
}

func recordingAudit(action string) *AuditSpec {
	return &AuditSpec{Category: storage.CategorySession, Action: action}
}

// recordingOf is the call's resolved recording.
func recordingOf(c *Call) *storage.TerminalRecording {
	rec, _ := c.Object.(*storage.TerminalRecording)
	return rec
}

// recordingFilter validates req into a storage filter, fetching one
// row more than the page to tell whether there is a next one.
func recordingFilter(pid string, req *ListRecordingsRequest) (storage.RecordingFilter, int, error) {
	limit := recordingPageDefault
	if n, err := strconv.Atoi(req.Limit); err == nil && n > 0 {
		limit = min(n, recordingPageMax)
	}
	f := storage.RecordingFilter{
		ProjectID: pid, HostID: req.HostID, UserID: req.UserID, AgentID: req.AgentID,
		Status: req.Status, Q: req.Q, Limit: limit + 1,
	}
	if req.Cursor != "" {
		t, err := time.Parse(time.RFC3339Nano, req.Cursor)
		if err != nil {
			return f, 0, Errorf(KindInvalidArgument, "cursor must be RFC3339Nano")
		}
		f.Cursor = &t
	}
	return f, limit, nil
}

func (s *Service) listRecordings(ctx context.Context, c *Call, req *ListRecordingsRequest) (*RecordingPage, error) {
	f, limit, err := recordingFilter(c.Resource.ProjectID, req)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.TerminalRecordings().List(ctx, f)
	if err != nil {
		return nil, &Error{Kind: KindInternal, Msg: "list recordings", Err: err}
	}
	page := &RecordingPage{}
	if s.recordings != nil {
		page.RecordingEnabled, page.RetentionDays = s.recordings.Enabled(), s.recordings.RetentionDays()
	}
	if len(rows) > limit {
		page.NextCursor = rows[limit-1].StartedAt.UTC().Format(time.RFC3339Nano)
		rows = rows[:limit]
	}
	names := s.newRecordingNames()
	page.Items = make([]RecordingView, 0, len(rows))
	for _, r := range rows {
		page.Items = append(page.Items, names.view(ctx, r))
	}
	// Total ignores the cursor, so the UI can show "X recordings"
	// without paging through. A failed count reads as 0.
	f.Cursor, f.Limit = nil, -1
	page.Total, _ = s.db.TerminalRecordings().Count(ctx, f)
	return page, nil
}

func (s *Service) getRecording(ctx context.Context, c *Call, _ *RecordingRequest) (*RecordingView, error) {
	v := s.newRecordingNames().view(ctx, recordingOf(c))
	return &v, nil
}

// finishedCast resolves the stored object of a finished recording.
func (s *Service) finishedCast(ctx context.Context, rec *storage.TerminalRecording) (*RecordingCast, error) {
	key, err := s.recordings.Key(rec)
	var info objstore.Info
	if err == nil {
		info, err = s.recordings.Store().Stat(ctx, key)
	}
	if errors.Is(err, objstore.ErrNotExist) {
		return nil, &Error{Kind: KindNotFound, Msg: "recording file removed", Err: ErrRecordingFileRemoved}
	}
	if err != nil {
		return nil, &Error{Kind: KindInternal, Msg: "open recording", Err: err}
	}
	return &RecordingCast{Recording: rec, Info: info, store: s.recordings.Store(), key: key}, nil
}

// notInProgress refuses a recording still being written.
func notInProgress(rec *storage.TerminalRecording) error {
	if rec.Status == storage.RecordingStatusRecording {
		return Errorf(KindConflict, "recording still in progress")
	}
	return nil
}

func (s *Service) openRecordingCast(ctx context.Context, c *Call, _ *RecordingRequest) (*RecordingCast, error) {
	rec := recordingOf(c)
	if err := notInProgress(rec); err != nil {
		return nil, err
	}
	if s.recordings == nil {
		return nil, Errorf(KindUnsupported, "recording disabled")
	}
	return s.finishedCast(ctx, rec)
}

func (s *Service) recordingDownloadURL(ctx context.Context, c *Call, _ *RecordingRequest) (*RecordingURL, error) {
	rec := recordingOf(c)
	if err := notInProgress(rec); err != nil {
		return nil, err
	}
	var p objstore.Presigner
	if s.recordings != nil {
		p, _ = s.recordings.Store().(objstore.Presigner)
	}
	if s.presignTTL <= 0 || p == nil {
		return nil, Errorf(KindNotFound, "presigned downloads are off on this server")
	}
	cast, err := s.finishedCast(ctx, rec)
	if KindOf(err) == KindNotFound {
		return nil, err
	}
	var u string
	if err == nil {
		u, err = p.PresignGet(ctx, cast.key, s.presignTTL, cast.Filename())
	}
	if err != nil {
		log.L.Warn("recording_presign_failed", "id", rec.ID, "error", err.Error())
		return nil, &Error{Kind: KindInternal, Msg: "presign recording", Err: err}
	}
	return &RecordingURL{URL: u, ExpiresAt: time.Now().Add(s.presignTTL).UTC()}, nil
}

func (s *Service) updateRecording(ctx context.Context, c *Call, req *UpdateRecordingRequest) (*RecordingView, error) {
	rec := recordingOf(c)
	c.setTarget("recording", rec.ID, "")
	if req.Title != nil {
		title := strings.TrimSpace(*req.Title)
		if len(title) > 200 {
			title = title[:200]
		}
		if err := s.db.TerminalRecordings().SetTitle(ctx, rec.ID, title); err != nil {
			return nil, &Error{Kind: KindInternal, Msg: "update recording", Err: err}
		}
		rec.Title = title
	}
	v := s.newRecordingNames().view(ctx, rec)
	return &v, nil
}

// deleteRecording removes the row and, best effort, the cast: a
// missing or unreadable file is logged so a botched recording can
// still be cleaned out of the list.
func (s *Service) deleteRecording(ctx context.Context, c *Call, _ *RecordingRequest) (*Done, error) {
	rec := recordingOf(c)
	c.setTarget("recording", rec.ID, "")
	if err := s.db.TerminalRecordings().Delete(ctx, rec.ID); err != nil {
		return nil, &Error{Kind: KindInternal, Msg: "delete recording", Err: err}
	}
	if s.recordings != nil {
		if err := s.recordings.DeleteFile(ctx, rec); err != nil {
			log.L.Warn("recording_file_unlink_failed", "id", rec.ID, "error", err.Error())
		}
	}
	return &Done{}, nil
}

// recordingNames resolves host and user names for recording views,
// once per id per call.
type recordingNames struct {
	db    *storage.DB
	hosts map[string]*storage.Host
	users map[string]string
}

func (s *Service) newRecordingNames() *recordingNames {
	return &recordingNames{db: s.db, hosts: map[string]*storage.Host{}, users: map[string]string{}}
}

func (n *recordingNames) host(ctx context.Context, id string) *storage.Host {
	if h, ok := n.hosts[id]; ok {
		return h
	}
	h, err := n.db.Hosts().GetByID(ctx, id)
	if err != nil {
		return nil
	}
	n.hosts[id] = h
	return h
}

func (n *recordingNames) user(ctx context.Context, id string) string {
	if name, ok := n.users[id]; ok {
		return name
	}
	u, err := n.db.Users().GetByID(ctx, id)
	if err != nil {
		return ""
	}
	n.users[id] = u.Username
	return u.Username
}

func (n *recordingNames) view(ctx context.Context, r *storage.TerminalRecording) RecordingView {
	v := RecordingView{
		ID: r.ID, ProjectID: r.ProjectID, HostID: r.HostID, AgentID: r.AgentID, UserID: r.UserID,
		Cols: r.Cols, Rows: r.Rows, Shell: r.Shell, Title: r.Title,
		SizeBytes: r.SizeBytes, DurationMs: r.DurationMs, FrameCount: r.FrameCount,
		Status: r.Status, ErrorMessage: r.ErrorMessage, StartedAt: r.StartedAt, EndedAt: r.EndedAt,
		Summary: r.Summary,
	}
	if r.HostID != "" {
		if h := n.host(ctx, r.HostID); h != nil {
			v.HostAlias, v.HostHostname = h.PrimaryAlias, h.Hostname
		}
	}
	if r.UserID != "" {
		v.Username = n.user(ctx, r.UserID)
	}
	return v
}

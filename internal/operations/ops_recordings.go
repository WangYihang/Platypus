package operations

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/objstore"
	"github.com/WangYihang/Platypus/internal/recording"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Terminal recordings: a project's recorded shell
// sessions, their metadata and their asciinema casts in the object
// store. A recording must belong to the project it is reached through
// (authz's ownership check): one of another project reads as "not
// found".

// recordingPageDefault is the size of a page of recordings when the
// caller names none.
const recordingPageDefault = 24

// ListRecordingsRequest lists a project's recordings, newest first,
// with optional filters. Limit and Cursor are as the query string
// gives them.
type ListRecordingsRequest struct {
	Project string `json:"project"`
	HostID  string `json:"host_id,omitempty"`
	UserID  string `json:"user_id,omitempty"`
	AgentID string `json:"agent_id,omitempty"`
	Status  string `json:"status,omitempty"`
	Kind    string `json:"kind,omitempty" jsonschema:"terminal or desktop. Both without it."`
	Q       string `json:"q,omitempty" jsonschema:"Free text matched against title, shell, host and agent."`
	// Limit is the page size (default 24, at most 200); a value that
	// is not a positive integer means the default.
	Limit string `json:"limit,omitempty"`
	// Cursor is next_cursor of the previous page.
	Cursor string `json:"cursor,omitempty"`
	// Sort is "" (newest first), started_at, duration or size.
	SortBy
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

// RecordingURLRequest asks for a link to the file of a recording.
type RecordingURLRequest struct {
	RecordingRequest
	// Unpacks says that who opens the link takes the Content-Encoding zstd.
	Unpacks bool `json:"-"`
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
	ID           string `json:"id"`
	Kind         string `json:"kind" enums:"terminal,desktop"`
	ProjectID    string `json:"project_id"`
	HostID       string `json:"host_id"`
	HostAlias    string `json:"host_alias,omitempty"`
	HostHostname string `json:"host_hostname,omitempty"`
	AgentID      string `json:"agent_id,omitempty"`
	UserID       string `json:"user_id,omitempty"`
	Username     string `json:"username,omitempty"`
	// HostUser is the user of the host that the shell ran as, because of the
	// role; absent for that of the agent.
	HostUser string `json:"host_user,omitempty"`
	Cols     int    `json:"cols"`
	Rows     int    `json:"rows"`
	Shell    string `json:"shell,omitempty"`
	Title    string `json:"title,omitempty"`
	// SizeBytes is what is stored. A terminal is packed soon after it ended, so
	// its download is larger.
	SizeBytes    int64      `json:"size_bytes"`
	DurationMs   int64      `json:"duration_ms"`
	FrameCount   int64      `json:"frame_count"`
	Status       string     `json:"status" enums:"recording,completed,failed"`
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

// RecordingCast is a finished recording without what was typed. The caller
// closes Body.
type RecordingCast struct {
	Filename string
	Body     io.ReadCloser
}

// RecordingFile is a file of a finished recording as it is stored. The
// caller closes Body.
type RecordingFile struct {
	Filename string
	ModTime  time.Time
	Body     io.ReadSeekCloser
}

// DesktopRecordingInput is the input of a finished recording of a desktop. The
// caller closes Body.
type DesktopRecordingInput struct{ Body io.ReadCloser }

// RecordingURL is a presigned URL of the complete file of a recording.
type RecordingURL struct {
	URL       string    `json:"url"`
	ExpiresAt time.Time `json:"expires_at"`
}

func castFilename(rec *storage.TerminalRecording) string {
	return fmt.Sprintf("recording-%s.cast", rec.ID)
}

func (s *Service) registerRecordings() {
	s.ListRecordings = define(s, Spec{
		Name: "list_recordings", Action: authz.RecordingsRead, Reach: ReachFiltered,
	}, s.listRecordings)
	s.GetRecording = define(s, Spec{
		Name: "get_recording", Action: authz.RecordingsRead, Reach: ReachHost,
	}, s.getRecording)
	s.OpenRecordingCast = define(s, Spec{
		Name: "open_recording_cast", Action: authz.RecordingsRead, Reach: ReachHost,
	}, s.openRecordingCast)
	s.OpenRecordingCastWithInput = define(s, Spec{
		Name: "open_recording_cast_with_input", Action: authz.RecordingsRead, Reach: ReachHost,
		Audit: recordingAudit("recording.input_read"),
	}, s.openRecordingCastWithInput)
	s.OpenDesktopRecording = define(s, Spec{
		Name: "open_desktop_recording", Action: authz.RecordingsRead, Reach: ReachHost,
	}, s.openDesktopRecording)
	s.OpenDesktopRecordingPointer = define(s, Spec{
		Name: "open_desktop_recording_pointer", Action: authz.RecordingsRead, Reach: ReachHost,
	}, s.openDesktopRecordingPointer)
	s.OpenDesktopRecordingInput = define(s, Spec{
		Name: "open_desktop_recording_input", Action: authz.RecordingsRead, Reach: ReachHost,
		Audit: recordingAudit("recording.input_read"),
	}, s.openDesktopRecordingInput)
	s.RecordingDownloadURL = define(s, Spec{
		Name: "recording_download_url", Action: authz.RecordingsRead, Reach: ReachHost,
		Audit: recordingAudit("recording.input_read"),
	}, s.recordingDownloadURL)
	s.UpdateRecording = define(s, Spec{
		Name: "update_recording", Action: authz.RecordingsManage, Reach: ReachHost, SideEffect: Destructive,
		Audit: recordingAudit("recording.update"),
	}, s.updateRecording)
	s.DeleteRecording = define(s, Spec{
		Name: "delete_recording", Action: authz.RecordingsManage, Reach: ReachHost, SideEffect: Destructive,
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

func recordingFilter(pid string, req *ListRecordingsRequest) storage.RecordingFilter {
	limit := recordingPageDefault
	if n, err := strconv.Atoi(req.Limit); err == nil && n > 0 {
		limit = n
	}
	return storage.RecordingFilter{
		ProjectID: pid, HostID: req.HostID, UserID: req.UserID, AgentID: req.AgentID,
		Status: req.Status, Kind: req.Kind, Q: req.Q,
		SortOpts: req.opts(), Limit: limit, Cursor: req.Cursor,
	}
}

func (s *Service) listRecordings(ctx context.Context, c *Call, req *ListRecordingsRequest) (*RecordingPage, error) {
	f := recordingFilter(c.Resource.ProjectID, req)
	rows, next, err := s.db.TerminalRecordings().List(ctx, c.visible(), f)
	if err != nil {
		return nil, listError("list recordings", err)
	}
	page := &RecordingPage{NextCursor: next}
	if s.recordings != nil {
		page.RecordingEnabled, page.RetentionDays = s.recordings.Enabled(), s.recordings.RetentionDays()
	}
	names := s.newRecordingNames()
	page.Items = make([]RecordingView, 0, len(rows))
	for _, r := range rows {
		page.Items = append(page.Items, names.view(ctx, r))
	}
	// Total ignores the cursor, so the UI can show "X recordings"
	// without paging through. A failed count reads as 0.
	page.Total, _ = s.db.TerminalRecordings().Count(ctx, c.visible(), f)
	return page, nil
}

func (s *Service) getRecording(ctx context.Context, c *Call, _ *RecordingRequest) (*RecordingView, error) {
	v := s.newRecordingNames().view(ctx, recordingOf(c))
	return &v, nil
}

// castError is the answer when a cast cannot be read.
func castError(err error) error {
	if errors.Is(err, objstore.ErrNotExist) {
		return Errorf(apierror.CodeGone, "recording file removed")
	}
	return &Error{Kind: apierror.CodeInternal, Msg: "open recording", Err: err}
}

// readable refuses a recording of another kind, one still being written, and
// all without a store.
func (s *Service) readable(rec *storage.TerminalRecording, kind string) error {
	if rec.Kind != kind {
		return Errorf(apierror.CodeNotFound, "this is the recording of a %s", rec.Kind)
	}
	if rec.Status == storage.RecordingStatusRecording {
		return Errorf(apierror.CodeConflict, "recording still in progress")
	}
	if s.recordings == nil {
		return Errorf(apierror.CodeNotConfigured, "recording disabled")
	}
	return nil
}

func (s *Service) openRecordingCast(ctx context.Context, c *Call, _ *RecordingRequest) (*RecordingCast, error) {
	rec := recordingOf(c)
	if err := s.readable(rec, storage.RecordingOfTerminal); err != nil {
		return nil, err
	}
	body, err := s.recordings.Open(ctx, rec)
	if err != nil {
		return nil, castError(err)
	}
	return &RecordingCast{Filename: castFilename(rec), Body: body}, nil
}

// recordingWithInput is the call's recording for who may also read what was
// typed: that takes RecordingsReadInput beside the operation's own permission.
func (s *Service) recordingWithInput(ctx context.Context, c *Call, kind string) (*storage.TerminalRecording, error) {
	rec := recordingOf(c)
	c.setTarget("recording", rec.ID, "")
	if _, err := s.authz.Authorize(ctx, &c.Caller.Principal, authz.RecordingsReadInput, c.Resource); err != nil {
		return nil, refuse(fromAuthz(err))
	}
	return rec, s.readable(rec, kind)
}

func (s *Service) openRecordingCastWithInput(ctx context.Context, c *Call, _ *RecordingRequest) (*RecordingFile, error) {
	rec, err := s.recordingWithInput(ctx, c, storage.RecordingOfTerminal)
	if err != nil {
		return nil, err
	}
	body, info, err := s.recordings.OpenWithInput(ctx, rec)
	if err != nil {
		return nil, castError(err)
	}
	return &RecordingFile{Filename: castFilename(rec), ModTime: info.ModTime, Body: body}, nil
}

func (s *Service) recordingDownloadURL(ctx context.Context, c *Call, req *RecordingURLRequest) (*RecordingURL, error) {
	rec, err := s.recordingWithInput(ctx, c, storage.RecordingOfTerminal)
	if err != nil {
		return nil, err
	}
	u, err := "", recording.ErrNoLinks
	if s.presignTTL > 0 {
		u, err = s.recordings.LinkWithInput(ctx, rec, s.presignTTL, castFilename(rec), req.Unpacks)
	}
	if errors.Is(err, recording.ErrNoLinks) {
		c.skipAudit() // nobody saw anything
		return nil, Errorf(apierror.CodeNotFound, "this server makes no link to this file")
	}
	if err != nil {
		return nil, castError(err)
	}
	return &RecordingURL{URL: u, ExpiresAt: time.Now().Add(s.presignTTL).UTC()}, nil
}

func (s *Service) openDesktopRecording(ctx context.Context, c *Call, _ *RecordingRequest) (*RecordingFile, error) {
	rec := recordingOf(c)
	if err := s.readable(rec, storage.RecordingOfDesktop); err != nil {
		return nil, err
	}
	body, err := s.recordings.OpenDesktop(ctx, rec)
	if err != nil {
		return nil, castError(err)
	}
	return &RecordingFile{Filename: "recording-" + rec.ID + ".desktop", ModTime: body.ModTime(), Body: body}, nil
}

func (s *Service) openDesktopRecordingPointer(ctx context.Context, c *Call, _ *RecordingRequest) (*DesktopRecordingInput, error) {
	rec := recordingOf(c)
	if err := s.readable(rec, storage.RecordingOfDesktop); err != nil {
		return nil, err
	}
	return desktopInput(s.recordings.OpenDesktopPointer(ctx, rec))
}

func (s *Service) openDesktopRecordingInput(ctx context.Context, c *Call, _ *RecordingRequest) (*DesktopRecordingInput, error) {
	rec, err := s.recordingWithInput(ctx, c, storage.RecordingOfDesktop)
	if err != nil {
		return nil, err
	}
	return desktopInput(s.recordings.OpenDesktopInput(ctx, rec))
}

func desktopInput(body io.ReadCloser, err error) (*DesktopRecordingInput, error) {
	if err != nil {
		return nil, castError(err)
	}
	return &DesktopRecordingInput{Body: body}, nil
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
			return nil, &Error{Kind: apierror.CodeInternal, Msg: "update recording", Err: err}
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
	err := s.db.TerminalRecordings().Delete(ctx, rec.ID)
	if storage.SaveProblemOf(err) == storage.SaveDiskFull && s.recordings != nil {
		// Without its file there may be room to delete the row. If not, that
		// works later: a recording may lack its file.
		if s.recordings.DeleteFile(ctx, rec) == nil {
			err = s.db.TerminalRecordings().Delete(ctx, rec.ID)
		}
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "delete recording", Err: err}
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
	found, err := n.db.Users().Names(ctx, []string{id})
	if err != nil {
		return ""
	}
	n.users[id] = found[id]
	return found[id]
}

func (n *recordingNames) view(ctx context.Context, r *storage.TerminalRecording) RecordingView {
	v := RecordingView{
		ID: r.ID, Kind: r.Kind, ProjectID: r.ProjectID, HostID: r.HostID, AgentID: r.AgentID, UserID: r.UserID, HostUser: r.HostUser,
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

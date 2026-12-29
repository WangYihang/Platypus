package operations

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/objstore"
	"github.com/WangYihang/Platypus/internal/recording"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// The session, terminal and recording operations,
// addressed the way the REST routes address them, in project A.

var sessionOps = []string{
	"list_sessions", "session_stats", "list_host_sessions", "dispatch", "open_terminal",
	"list_recordings", "get_recording", "open_recording_cast", "open_recording_cast_with_input", "recording_download_url",
	"open_desktop_recording", "open_desktop_recording_pointer", "open_desktop_recording_input",
	"update_recording", "delete_recording",
}

// sessionFixture is the operations fixture with every agent connected,
// a recording store, and a finished recording (with its cast) in each
// project.
type sessionFixture struct {
	*fixture
	store objstore.Store
	recs  map[string]string // by project
}

func newSessionFixture(t *testing.T) *sessionFixture {
	t.Helper()
	f := &sessionFixture{fixture: newFixture(t), recs: map[string]string{}}
	links := fakeAgents(t, func(agentID string, _ *v2pb.RpcRequest) *v2pb.RpcResponse {
		return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_Exec{Exec: &v2pb.ExecResponse{Stdout: []byte(agentID)}}}
	}, f.hostA.AgentID, f.hostB.AgentID, f.dbA.AgentID, f.dbB.AgentID)
	store, err := objstore.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f.store = store
	mgr := recording.NewWithStore(f.db, store, "recordings/", t.TempDir(), true)
	f.svc = New(Deps{DB: f.db, Links: links, Recordings: mgr})
	ctx := context.Background()
	for _, h := range []*storage.Host{f.dbA, f.dbB} {
		id := "rec-" + h.ProjectID
		if err := f.db.TerminalRecordings().Create(ctx, &storage.TerminalRecording{
			ID: id, ProjectID: h.ProjectID, HostID: h.ID, AgentID: h.AgentID, UserID: "u-global-admin",
			Cols: 80, Rows: 24, FilePath: id + ".cast", Status: storage.RecordingStatusCompleted, StartedAt: time.Now().UTC(),
		}); err != nil {
			t.Fatal(err)
		}
		if err := objstore.PutBytes(ctx, store, "recordings/"+id+".cast", []byte("{}\n"), objstore.PutOptions{}); err != nil {
			t.Fatal(err)
		}
		f.recs[h.ProjectID] = id
		if err := f.db.Sessions().Insert(ctx, &storage.Session{
			ID: "sess-" + h.ProjectID, ProjectID: h.ProjectID, HostID: h.ID, ConnectedAt: time.Now().UTC(),
		}); err != nil {
			t.Fatal(err)
		}
		if err := f.db.Sessions().SetGroupDispatch(ctx, "sess-"+h.ProjectID, true); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

// call runs op on project A's objects, or on h's project's when h is
// in B (cross-project probes address them through A).
func (f *sessionFixture) call(name string, c *Caller, h *storage.Host) error {
	ctx := context.Background()
	rec := RecordingRequest{Project: "A", ID: f.recs[h.ProjectID]}
	var err error
	switch name {
	case "list_sessions":
		_, err = f.svc.ListSessions.Do(ctx, c, &ListSessionsRequest{Project: "A"})
	case "session_stats":
		_, err = f.svc.SessionStats.Do(ctx, c, &SessionStatsRequest{Project: "A"})
	case "list_host_sessions":
		_, err = f.svc.ListHostSessions.Do(ctx, c, &ListHostSessionsRequest{Project: "A", HostID: h.ID})
	case "dispatch":
		_, err = f.svc.Dispatch.Do(ctx, c, &DispatchRequest{Project: "A", Command: "id"})
	case "open_terminal":
		_, err = f.svc.OpenTerminal.Do(ctx, c, &TerminalRequest{Project: "A", AgentID: h.AgentID})
	case "list_recordings":
		_, err = f.svc.ListRecordings.Do(ctx, c, &ListRecordingsRequest{Project: "A"})
	case "get_recording":
		_, err = f.svc.GetRecording.Do(ctx, c, &rec)
	case "open_recording_cast":
		var cast *RecordingCast
		if cast, err = f.svc.OpenRecordingCast.Do(ctx, c, &rec); err == nil {
			_ = cast.Body.Close()
		}
	case "open_recording_cast_with_input":
		_, err = f.svc.OpenRecordingCastWithInput.Do(ctx, c, &rec)
	case "open_desktop_recording":
		_, err = f.svc.OpenDesktopRecording.Do(ctx, c, &rec)
	case "open_desktop_recording_pointer":
		_, err = f.svc.OpenDesktopRecordingPointer.Do(ctx, c, &rec)
	case "open_desktop_recording_input":
		_, err = f.svc.OpenDesktopRecordingInput.Do(ctx, c, &rec)
	case "recording_download_url":
		_, err = f.svc.RecordingDownloadURL.Do(ctx, c, &RecordingURLRequest{RecordingRequest: rec})
	case "update_recording":
		title := "t"
		_, err = f.svc.UpdateRecording.Do(ctx, c, &UpdateRecordingRequest{RecordingRequest: rec, Title: &title})
	case "delete_recording":
		_, err = f.svc.DeleteRecording.Do(ctx, c, &rec)
	default:
		panic(name)
	}
	return err
}

// unavailable is the answer of recording_download_url on a store that cannot
// sign, and of the desktop operations to the recording of a terminal:
// authorized, but not there.
func unavailable(op string, err error) bool {
	return (op == "recording_download_url" || strings.HasPrefix(op, "open_desktop_")) && KindOf(err) == apierror.CodeNotFound && !Refused(err)
}

func TestSessionOperationsAuthorizationMatrix(t *testing.T) {
	reads := []string{"list_sessions", "session_stats", "list_host_sessions", "list_recordings", "get_recording", "open_recording_cast",
		"open_desktop_recording", "open_desktop_recording_pointer"}
	operator := append(slices.Clone(reads), "dispatch", "open_terminal", "update_recording", "delete_recording")
	admin := append(slices.Clone(operator), "open_recording_cast_with_input", "open_desktop_recording_input", "recording_download_url")
	want := map[string][]string{
		"viewer":       reads,
		"operator":     operator,
		"admin":        admin,
		"global-admin": admin,
		"non-member":   nil,
	}
	for role, ok := range want {
		for _, op := range sessionOps {
			// A fresh fixture per call: deletes change state.
			f := newSessionFixture(t)
			err := f.call(op, f.callers[role], f.dbA)
			if got, exp := authorized(err), slices.Contains(ok, op); got != exp {
				t.Errorf("%s %s: authorized=%v want %v (err %v)", role, op, got, exp, err)
			}
			if !authorized(err) && KindOf(err) != apierror.CodeForbidden {
				t.Errorf("%s %s: refusal kind %s (%v)", role, op, KindOf(err), err)
			}
			if authorized(err) && err != nil && !unavailable(op, err) {
				t.Errorf("%s %s: %v", role, op, err)
			}
		}
	}
}

// A custom project role holding one permission may run exactly the
// operations that declare it.
func TestSessionOperationsCustomRolePerPermission(t *testing.T) {
	f := newSessionFixture(t)
	ctx := context.Background()
	now := time.Now().UTC()
	for _, perm := range []authz.Action{authz.HostsRead, authz.HostsExec, authz.RecordingsRead, authz.RecordingsManage, authz.FilesRead} {
		slug := "only-" + strings.ReplaceAll(string(perm), ":", "-")
		if err := f.db.Roles().Create(ctx, &storage.Role{Slug: slug, Name: slug, IsProject: true, CreatedAt: now, UpdatedAt: now},
			[]string{string(perm)}); err != nil {
			t.Fatal(err)
		}
		u := &user.User{ID: "u-" + slug, Username: slug, PasswordHash: "x", Role: user.RoleViewer, CreatedAt: now}
		if err := f.db.Users().Create(ctx, u); err != nil {
			t.Fatal(err)
		}
		if err := f.db.Projects().AddMember(ctx, "A", u.ID, user.Role(slug)); err != nil {
			t.Fatal(err)
		}
		c := &Caller{UserID: u.ID, Username: slug, Role: user.RoleViewer, Origin: OriginREST}
		for _, op := range sessionOps {
			if op == "delete_recording" {
				continue // checked last, it removes the recording
			}
			// What was typed takes two permissions, so one is never enough.
			exp := specAction(f.svc, op) == perm && !slices.Contains([]string{"open_recording_cast_with_input", "open_desktop_recording_input", "recording_download_url"}, op)
			if got := authorized(f.call(op, c, f.dbA)); got != exp {
				t.Errorf("role with %s, %s: authorized=%v want %v", perm, op, got, exp)
			}
		}
		if got, exp := authorized(f.call("delete_recording", c, f.dbA)), perm == authz.RecordingsManage; got != exp {
			t.Errorf("role with %s, delete_recording: authorized=%v want %v", perm, got, exp)
		}
	}
}

// Recordings, hosts and agents of another project are refused through
// project A, even to a global admin: a recording or a host reads as
// missing, an agent is "not in project". Nothing of project B changes.
func TestSessionOperationsCrossProject(t *testing.T) {
	for _, role := range []string{"admin", "global-admin"} {
		f := newSessionFixture(t)
		for op, want := range map[string]string{
			"get_recording":                  "recording not found",
			"open_recording_cast":            "recording not found",
			"open_recording_cast_with_input": "recording not found",
			"recording_download_url":         "recording not found",
			"update_recording":               "recording not found",
			"delete_recording":               "recording not found",
			"list_host_sessions":             "host not found",
			"open_terminal":                  "agent not in project",
		} {
			err := f.call(op, f.callers[role], f.dbB)
			if !Refused(err) || err.Error() != want {
				t.Errorf("%s %s on B: %v, want refused %q", role, op, err, want)
			}
		}
		rec, err := f.db.TerminalRecordings().Get(context.Background(), f.recs["B"])
		if err != nil || rec.Title != "" {
			t.Errorf("%s: B's recording after the probes: %+v, %v", role, rec, err)
		}
		if _, err := f.store.Stat(context.Background(), "recordings/"+f.recs["B"]+".cast"); err != nil {
			t.Errorf("%s: B's cast after the probes: %v", role, err)
		}
	}
}

// Lists stay in their project: A's sessions, recordings and dispatch
// never include B's.
func TestSessionOperationsListsStayInProject(t *testing.T) {
	f := newSessionFixture(t)
	ctx := context.Background()
	op := f.callers["operator"]
	sessions, err := f.svc.ListSessions.Do(ctx, op, &ListSessionsRequest{Project: "A", Live: "true"})
	if err != nil || len(sessions.Sessions) != 1 || sessions.Sessions[0].ProjectID != "A" {
		t.Fatalf("A's live sessions: %+v, %v", sessions, err)
	}
	recs, err := f.svc.ListRecordings.Do(ctx, op, &ListRecordingsRequest{Project: "A"})
	if err != nil || recs.Total != 1 || len(recs.Items) != 1 || recs.Items[0].ID != f.recs["A"] || recs.Items[0].Username != "global-admin" {
		t.Fatalf("A's recordings: %+v, %v", recs, err)
	}
	res, err := f.svc.Dispatch.Do(ctx, op, &DispatchRequest{Project: "A", Command: "id"})
	if err != nil || len(res.Results) != 1 || res.Results[0].Output != f.dbA.AgentID {
		t.Fatalf("dispatch in A: %+v, %v", res, err)
	}
}

// Input is validated after authorization: a caller without access
// learns nothing from a bad request.
func TestSessionOperationsValidateAfterAuthorization(t *testing.T) {
	f := newSessionFixture(t)
	ctx := context.Background()
	for role, kind := range map[string]apierror.Code{"non-member": apierror.CodeForbidden, "viewer": apierror.CodeInvalidArgument} {
		c := f.callers[role]
		if _, err := f.svc.ListSessions.Do(ctx, c, &ListSessionsRequest{Project: "A", Limit: "x"}); KindOf(err) != kind {
			t.Errorf("%s list_sessions bad limit: %v, want %s", role, err, kind)
		}
		if _, err := f.svc.ListRecordings.Do(ctx, c, &ListRecordingsRequest{Project: "A", Cursor: "x"}); KindOf(err) != kind {
			t.Errorf("%s list_recordings bad cursor: %v, want %s", role, err, kind)
		}
	}
	title := "t"
	for role, kind := range map[string]apierror.Code{"viewer": apierror.CodeForbidden, "operator": apierror.CodeInvalidArgument} {
		_, err := f.svc.Dispatch.Do(ctx, f.callers[role], &DispatchRequest{Project: "A"})
		if KindOf(err) != kind {
			t.Errorf("%s dispatch without a command: %v, want %s", role, err, kind)
		}
	}
	// Check authorizes only: what an adapter calls for a body it
	// cannot parse.
	for role, refused := range map[string]bool{"viewer": true, "operator": false} {
		err := f.svc.UpdateRecording.Check(ctx, f.callers[role], &UpdateRecordingRequest{
			Project: "A", ID: f.recs["A"], Title: &title,
		})
		if Refused(err) != refused {
			t.Errorf("%s update_recording check: %v, want refused=%v", role, err, refused)
		}
	}
	if err := f.svc.UpdateRecording.Check(ctx, f.callers["operator"], &UpdateRecordingRequest{
		Project: "A", ID: f.recs["B"],
	}); !Refused(err) || err.Error() != "recording not found" {
		t.Errorf("check of B's recording through A: %v", err)
	}
}

// The terminal's activity rows: "shell.open" by the operation, refused
// attempts included, and "shell.close" with the session's lifetime
// when the handler reports it closed.
func TestTerminalActivityRows(t *testing.T) {
	f := newSessionFixture(t)
	rec := activity.New(f.db)
	activity.SetRecorder(rec)
	t.Cleanup(func() { activity.SetRecorder(nil) })
	ctx := context.Background()
	if _, err := f.svc.OpenTerminal.Do(ctx, f.callers["viewer"], &TerminalRequest{Project: "A", AgentID: f.dbA.AgentID}); !Refused(err) {
		t.Fatalf("viewer opened a terminal: %v", err)
	}
	term, err := f.svc.OpenTerminal.Do(ctx, f.callers["operator"], &TerminalRequest{Project: "A", AgentID: f.dbA.AgentID})
	if err != nil {
		t.Fatal(err)
	}
	if term.Host.ID != f.dbA.ID {
		t.Fatalf("terminal on %s, want %s", term.Host.ID, f.dbA.ID)
	}
	stream, err := term.OpenShell(ctx, &v2pb.ProcessOpenRequest{Command: "/bin/sh", Pty: true})
	if err != nil {
		t.Fatalf("open shell: %v", err)
	}
	_ = stream.Close()
	term.Closed("", nil)
	rec.Close()
	pid := "A"
	rows, _, err := f.db.Activities().List(ctx, storage.AllHosts(), storage.ActivityFilter{ProjectID: &pid, Categories: []string{storage.CategorySession}})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for _, r := range rows {
		got[r.Action+"/"+r.Outcome]++
		if r.Outcome == storage.OutcomeSuccess && r.TargetID != f.dbA.AgentID {
			t.Errorf("%s row targets %q", r.Action, r.TargetID)
		}
	}
	for _, k := range []string{"shell.open/" + storage.OutcomeDenied, "shell.open/" + storage.OutcomeSuccess, "shell.close/" + storage.OutcomeSuccess} {
		if got[k] != 1 {
			t.Errorf("%s rows = %d (all: %v)", k, got[k], got)
		}
	}
}

// The statistics count every session, not a page of them; live follows
// the rule of a live list: the agent is registered now.
func TestSessionStatsAndSearch(t *testing.T) {
	f := newSessionFixture(t)
	ctx := context.Background()
	viewer := f.callers["viewer"]
	now := time.Now().UTC()
	const extra = storage.MaxPageLimit + 5
	for i := range extra {
		id := fmt.Sprintf("many-%d", i)
		if err := f.db.Sessions().Insert(ctx, &storage.Session{
			ID: id, ProjectID: "A", HostID: f.hostA.ID, RemoteAddr: "203.0.113.7:1", ConnectedAt: now,
		}); err != nil {
			t.Fatal(err)
		}
		if i > 0 {
			if err := f.db.Sessions().End(ctx, id, storage.EndedByPeer, nil); err != nil {
				t.Fatal(err)
			}
		}
	}
	// Open since before the window: live, but not opened in it.
	if err := f.db.Sessions().Insert(ctx, &storage.Session{
		ID: "old", ProjectID: "A", HostID: f.dbA.ID, ConnectedAt: now.Add(-72 * time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	// Open in the database, but its agent is not registered.
	gone, err := f.db.Hosts().Upsert(ctx, &storage.HostIdentity{
		ProjectID: "A", MachineID: "m-gone", Fingerprint: "fp-gone", Hostname: "gone", AgentID: "ag-gone", SeenAt: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.Sessions().Insert(ctx, &storage.Session{
		ID: "stale", ProjectID: "A", HostID: gone.ID, ConnectedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	st, err := f.svc.SessionStats.Do(ctx, viewer, &SessionStatsRequest{Project: "A"})
	if err != nil {
		t.Fatal(err)
	}
	// extra, the fixture's own and the stale one.
	if st.Total != extra+2 || st.Live != 3 || len(st.Hourly) != SessionStatsHours {
		t.Fatalf("total %d live %d hours %d", st.Total, st.Live, len(st.Hourly))
	}
	if len(st.TopHosts) != 3 || st.TopHosts[0].HostID != f.hostA.ID || st.TopHosts[0].Count != extra || st.TopHosts[0].Hostname != "web" {
		t.Fatalf("top hosts: %+v", st.TopHosts)
	}
	// Newest first: the last of the many was closed after it was opened.
	if len(st.Recent) != sessionStatsRecent || !st.Recent[0].Closed || st.Recent[0].HostID != f.hostA.ID || st.Recent[0].Hostname != "web" {
		t.Fatalf("recent: %+v", st.Recent)
	}

	// A search reaches rows past the first page.
	res, err := f.svc.ListSessions.Do(ctx, viewer, &ListSessionsRequest{Project: "A", Query: " OLD "})
	if err != nil || len(res.Sessions) != 1 || res.Sessions[0].ID != "old" {
		t.Fatalf("search by id: %+v %v", res, err)
	}
}

// Each look at what was typed, and each refusal, is in the activity log; a
// look at the screen, and a link that the server cannot make, are not.
func TestRecordingInputActivity(t *testing.T) {
	f := newSessionFixture(t)
	rec := activity.New(f.db)
	activity.SetRecorder(rec)
	t.Cleanup(func() { activity.SetRecorder(nil) })
	for _, op := range []string{"open_recording_cast", "recording_download_url", "open_recording_cast_with_input"} {
		_ = f.call(op, f.callers["admin"], f.dbA)
	}
	_ = f.call("open_recording_cast_with_input", f.callers["operator"], f.dbA)
	rec.Close()
	rows, _, err := f.db.Activities().List(t.Context(), storage.AllHosts(), storage.ActivityFilter{})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range rows {
		got = append(got, r.Action+" "+r.TargetID+" "+r.Outcome)
	}
	slices.Sort(got)
	want := []string{"recording.input_read rec-A denied", "recording.input_read rec-A success"}
	if !slices.Equal(got, want) {
		t.Errorf("activity rows %q, want %q", got, want)
	}
}

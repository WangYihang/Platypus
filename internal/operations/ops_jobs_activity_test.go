package operations

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/logingest"
	"github.com/WangYihang/Platypus/internal/resumable"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// The resumable-job, activity-log and host-log operations (#441 batch
// 4), addressed the way the REST routes address them, in project A.

var jobActivityOps = []string{
	"list_resumable_jobs", "get_resumable_job", "start_resumable_job", "cancel_resumable_job",
	"list_resumable_schedules", "create_resumable_schedule", "delete_resumable_schedule",
	"list_activities", "list_all_activities", "export_activities", "export_all_activities",
	"host_logs",
}

// fakeRunner starts and cancels jobs without running them.
type fakeRunner struct{ db *storage.DB }

func (r fakeRunner) Start(ctx context.Context, req resumable.StartRequest) (*storage.ResumableJob, error) {
	now := time.Now().UnixMilli()
	j := &storage.ResumableJob{
		ID: "started-" + req.AgentID, ProjectID: req.ProjectID, HostID: req.HostID, AgentID: req.AgentID,
		PluginID: req.PluginID, Method: req.Method, RequestJSON: "{}", State: storage.ResumableStateRunning,
		CreatedBy: req.CreatedBy, CreatedAt: now, UpdatedAt: now, NextRunAt: now,
	}
	return j, r.db.ResumableJobs().Create(ctx, j)
}

func (r fakeRunner) Cancel(ctx context.Context, id string) (bool, error) {
	return r.db.ResumableJobs().Cancel(ctx, id, time.Now())
}

func (fakeRunner) ValidateRequest(_, _ string, req []byte) ([]byte, error) {
	if len(req) == 0 {
		return []byte("{}"), nil
	}
	return req, nil
}

func (fakeRunner) Config() resumable.Config { return resumable.Config{DefaultPause: time.Second} }

type fakeLogs struct{}

func (fakeLogs) Counts(string) map[string]int { return map[string]int{"": 1} }
func (fakeLogs) Since() time.Time             { return time.Time{} }
func (fakeLogs) Recent(agentID string, _ logingest.Query) []logingest.Entry {
	return []logingest.Entry{{Message: "line of " + agentID}}
}

func (fakeLogs) Status(string) logingest.Status { return logingest.Status{Streaming: true} }

// jobFixture is the operations fixture with a runner, a log window,
// and a running job and a schedule in each project.
type jobFixture struct {
	*fixture
	jobs, scheds map[string]string // by project
}

func newJobFixture(t *testing.T) *jobFixture {
	t.Helper()
	f := &jobFixture{fixture: newFixture(t), jobs: map[string]string{}, scheds: map[string]string{}}
	f.svc = New(Deps{DB: f.db, Resumable: fakeRunner{db: f.db}, Logs: fakeLogs{}})
	ctx := context.Background()
	now := time.Now().UnixMilli()
	for _, h := range []*storage.Host{f.dbA, f.dbB} {
		j := &storage.ResumableJob{
			ID: "job-" + h.ProjectID, ProjectID: h.ProjectID, HostID: h.ID, AgentID: h.AgentID,
			PluginID: "p", Method: "m", RequestJSON: "{}", State: storage.ResumableStateRunning,
			CreatedAt: now, UpdatedAt: now, NextRunAt: now + 3_600_000,
		}
		if err := f.db.ResumableJobs().Create(ctx, j); err != nil {
			t.Fatal(err)
		}
		sc := &storage.ResumableJobSchedule{
			ID: "sched-" + h.ProjectID, ProjectID: h.ProjectID, PluginID: "p", Method: "m", RequestJSON: "{}",
			PauseMs: 1, Every: "daily", Enabled: true, NextRunAt: now + 3_600_000, CreatedAt: now,
		}
		if err := f.db.ResumableJobs().CreateSchedule(ctx, sc); err != nil {
			t.Fatal(err)
		}
		f.jobs[h.ProjectID], f.scheds[h.ProjectID] = j.ID, sc.ID
	}
	return f
}

// call runs op on project A's objects, or on h's project's when h is
// in B (cross-project probes address them through A).
func (f *jobFixture) call(name string, c *Caller, h *storage.Host) error {
	ctx := context.Background()
	job, sched := f.jobs[h.ProjectID], f.scheds[h.ProjectID]
	var err error
	switch name {
	case "list_resumable_jobs":
		_, err = f.svc.ListResumableJobs.Do(ctx, c, &ListResumableJobsRequest{Project: "A"})
	case "get_resumable_job":
		_, err = f.svc.GetResumableJob.Do(ctx, c, &ResumableJobRequest{Project: "A", JobID: job})
	case "start_resumable_job":
		_, err = f.svc.StartResumableJob.Do(ctx, c, &StartResumableJobRequest{Project: "A", AgentID: h.AgentID, PluginID: "q", Method: "m"})
	case "cancel_resumable_job":
		_, err = f.svc.CancelResumableJob.Do(ctx, c, &ResumableJobRequest{Project: "A", JobID: job})
	case "list_resumable_schedules":
		_, err = f.svc.ListResumableSchedules.Do(ctx, c, &ListResumableSchedulesRequest{Project: "A"})
	case "create_resumable_schedule":
		_, err = f.svc.CreateResumableSchedule.Do(ctx, c, &CreateResumableScheduleRequest{Project: "A", AgentID: h.AgentID, PluginID: "p", Method: "m", Every: "daily"})
	case "delete_resumable_schedule":
		_, err = f.svc.DeleteResumableSchedule.Do(ctx, c, &ResumableScheduleRequest{Project: "A", ScheduleID: sched})
	case "list_activities":
		_, err = f.svc.ListActivities.Do(ctx, c, &ListActivitiesRequest{Project: "A"})
	case "list_all_activities":
		_, err = f.svc.ListAllActivities.Do(ctx, c, &ListAllActivitiesRequest{})
	case "export_activities":
		_, err = f.svc.ExportActivities.Do(ctx, c, &ExportActivitiesRequest{Project: "A", Format: "jsonl"})
	case "export_all_activities":
		_, err = f.svc.ExportAllActivities.Do(ctx, c, &ExportAllActivitiesRequest{Format: "jsonl"})
	case "host_logs":
		_, err = f.svc.HostLogs.Do(ctx, c, &HostLogsRequest{Project: "A", HostID: h.ID})
	default:
		panic(name)
	}
	return err
}

func TestJobActivityOperationsAuthorizationMatrix(t *testing.T) {
	reads := []string{"list_resumable_jobs", "get_resumable_job", "list_resumable_schedules", "list_activities", "export_activities"}
	operator := append(slices.Clone(reads), "start_resumable_job", "cancel_resumable_job", "create_resumable_schedule", "delete_resumable_schedule")
	admin := append(slices.Clone(operator), "host_logs")
	want := map[string][]string{
		"viewer":       reads,
		"operator":     operator,
		"admin":        admin,
		"global-admin": jobActivityOps,
		"non-member":   nil,
	}
	for role, ok := range want {
		for _, op := range jobActivityOps {
			// A fresh fixture per call: starts and cancels change state.
			f := newJobFixture(t)
			err := f.call(op, f.callers[role], f.dbA)
			if got, exp := authorized(err), slices.Contains(ok, op); got != exp {
				t.Errorf("%s %s: authorized=%v want %v (err %v)", role, op, got, exp, err)
			}
			if !authorized(err) && KindOf(err) != apierror.CodeForbidden {
				t.Errorf("%s %s: refusal kind %s (%v)", role, op, KindOf(err), err)
			}
			if authorized(err) && err != nil {
				t.Errorf("%s %s: %v", role, op, err)
			}
		}
	}
}

// A custom project role holding one permission may run exactly the
// project operations that declare it. The global activity log is
// global: no project role reaches it.
func TestJobActivityOperationsCustomRolePerPermission(t *testing.T) {
	f := newJobFixture(t)
	ctx := context.Background()
	now := time.Now().UTC()
	for _, perm := range []authz.Action{authz.HostsRead, authz.RPCInvoke, authz.ActivityRead, authz.ActivityExport, authz.HostsLogs} {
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
		for _, op := range jobActivityOps {
			global := op == "list_all_activities" || op == "export_all_activities"
			exp := specAction(f.svc, op) == perm && !global
			err := f.call(op, c, f.dbA)
			if got := authorized(err); got != exp {
				t.Errorf("role with %s, %s: authorized=%v want %v (err %v)", perm, op, got, exp, err)
			}
		}
	}
}

// Jobs, schedules, agents and hosts of another project are refused
// through project A, even to a global admin: jobs and schedules read
// as missing, an agent is "not in project", a host is not found.
func TestJobActivityOperationsCrossProject(t *testing.T) {
	for _, role := range []string{"admin", "global-admin"} {
		for op, want := range map[string]string{
			"get_resumable_job":         "job not found",
			"cancel_resumable_job":      "job not found",
			"delete_resumable_schedule": "schedule not found",
			"start_resumable_job":       "agent ag-db-b not in project",
			"create_resumable_schedule": "agent ag-db-b not in project",
			"host_logs":                 "host not found",
		} {
			f := newJobFixture(t)
			err := f.call(op, f.callers[role], f.dbB)
			if err == nil || err.Error() != want || !Refused(err) {
				t.Errorf("%s %s on project B's object: %v, want refused %q", role, op, err, want)
			}
		}
		f := newJobFixture(t)
		ghost := &storage.Host{ProjectID: "B", AgentID: "ghost"}
		if err := f.call("start_resumable_job", f.callers[role], ghost); err == nil || err.Error() != "agent ghost not in project" {
			t.Errorf("%s start on an unknown agent: %v", role, err)
		}
	}
	f := newJobFixture(t)
	if _, err := f.svc.ListResumableJobs.Do(context.Background(), f.callers["admin"], &ListResumableJobsRequest{Project: "B"}); KindOf(err) != apierror.CodeForbidden {
		t.Errorf("jobs of B by an admin of A: %v, want forbidden", err)
	}
}

// Starting a job is audited on the agent, named by its hostname, and
// the job belongs to the caller and the project; a denied start is
// audited too.
func TestStartResumableJobAudits(t *testing.T) {
	f := newJobFixture(t)
	ctx := context.Background()
	rec := activity.New(f.db)
	activity.SetRecorder(rec)
	t.Cleanup(func() { activity.SetRecorder(nil) })

	res, err := f.svc.StartResumableJob.Do(ctx, f.callers["operator"], &StartResumableJobRequest{
		Project: "A", AgentID: f.hostA.AgentID, PluginID: "q", Method: "m",
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Job.ProjectID != "A" || res.Job.HostID != f.hostA.ID || res.Job.CreatedBy != f.callers["operator"].UserID {
		t.Fatalf("job = %+v", res.Job)
	}
	if _, err := f.svc.StartResumableJob.Do(ctx, f.callers["viewer"], &StartResumableJobRequest{
		Project: "A", AgentID: f.hostA.AgentID, PluginID: "q", Method: "m",
	}); !Refused(err) {
		t.Fatalf("viewer start: %v", err)
	}
	rec.Close()
	pid := "A"
	rows, _, err := f.db.Activities().List(ctx, storage.AllHosts(), storage.ActivityFilter{ProjectID: &pid, Actions: []string{"resumable_job.start"}})
	if err != nil {
		t.Fatal(err)
	}
	var ok, denied bool
	for _, r := range rows {
		switch r.Outcome {
		case storage.OutcomeSuccess:
			ok = r.TargetType == "agent" && r.TargetID == f.hostA.AgentID && r.TargetLabel == "web" &&
				strings.Contains(r.Meta, `"job_id":"`+res.Job.ID+`"`)
		case storage.OutcomeDenied:
			denied = r.ActorUser == f.callers["viewer"].UserID
		}
	}
	if !ok || !denied {
		t.Fatalf("audit rows: %+v", rows)
	}
}

// What a caller sees of the activity log: a project's rows to its
// members; project-less rows merged into the listing all to a global
// admin, otherwise only the caller's own; the server-wide log to
// global admins only. Exports see the same rows.
func TestActivityVisibility(t *testing.T) {
	f := newJobFixture(t)
	ctx := context.Background()
	at := time.Now().UTC()
	strp := func(s string) *string { return &s }
	seed := []*storage.Activity{
		{ProjectID: strp("A"), ActorUser: "someone", Category: storage.CategoryAgent, Action: "a.row"},
		{ProjectID: strp("B"), ActorUser: "someone", Category: storage.CategoryAgent, Action: "b.row"},
		{ActorUser: f.callers["viewer"].UserID, Category: storage.CategoryAuth, Action: "viewer.login"},
		{ActorUser: "u-other", Category: storage.CategoryAuth, Action: "other.login"},
	}
	for i, a := range seed {
		a.At, a.ActorType, a.Outcome = at.Add(time.Duration(i)*time.Second), storage.ActorTypeUser, storage.OutcomeSuccess
		if err := f.db.Activities().Record(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	actions := func(rows []*storage.Activity) []string {
		var out []string
		for _, r := range rows {
			out = append(out, r.Action)
		}
		slices.Sort(out)
		return out
	}
	for role, want := range map[string][]string{
		"viewer":       {"a.row", "viewer.login"},
		"admin":        {"a.row"},
		"global-admin": {"a.row", "other.login", "viewer.login"},
	} {
		page, err := f.svc.ListActivities.Do(ctx, f.callers[role], &ListActivitiesRequest{Project: "A", IncludeGlobal: true, IncludeTotal: true})
		if err != nil {
			t.Fatal(err)
		}
		if got := actions(page.Items); !slices.Equal(got, want) || *page.Total != int64(len(want)) {
			t.Errorf("%s project A with global rows: %v (total %d), want %v", role, got, *page.Total, want)
		}
		exp, err := f.svc.ExportActivities.Do(ctx, f.callers[role], &ExportActivitiesRequest{Project: "A", IncludeGlobal: true, Format: "csv"})
		if err != nil {
			t.Fatal(err)
		}
		var all []*storage.Activity
		for {
			rows, err := exp.Next(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if rows == nil {
				break
			}
			all = append(all, rows...)
		}
		var exported []string
		for _, a := range actions(all) {
			if a != "activities.export" {
				exported = append(exported, a)
			}
		}
		if !slices.Equal(exported, want) {
			t.Errorf("%s export of project A with global rows: %v, want %v", role, exported, want)
		}
		page, err = f.svc.ListActivities.Do(ctx, f.callers[role], &ListActivitiesRequest{Project: "A"})
		if err != nil || !slices.Equal(actions(page.Items), []string{"a.row"}) {
			t.Errorf("%s project A alone: %v %v", role, actions(page.Items), err)
		}
	}
	if _, err := f.svc.ListActivities.Do(ctx, f.callers["non-member"], &ListActivitiesRequest{Project: "A", IncludeGlobal: true}); KindOf(err) != apierror.CodeForbidden {
		t.Errorf("non-member: %v, want forbidden", err)
	}
	for _, role := range []string{"viewer", "admin", "non-member"} {
		if _, err := f.svc.ListAllActivities.Do(ctx, f.callers[role], &ListAllActivitiesRequest{}); KindOf(err) != apierror.CodeForbidden {
			t.Errorf("%s global log: %v, want forbidden", role, err)
		}
	}
	page, err := f.svc.ListAllActivities.Do(ctx, f.callers["global-admin"], &ListAllActivitiesRequest{})
	if err != nil || len(page.Items) < len(seed) {
		t.Errorf("global admin global log: %d rows, %v", len(page.Items), err)
	}
}

// A row names its actor for whoever may read it: the username, also of a
// token's owner, or the host of an agent of the row's own project. The
// filter takes the username or the id and widens nothing.
func TestActivityActorNames(t *testing.T) {
	f := newJobFixture(t)
	ctx := context.Background()
	viewer := f.callers["viewer"]
	u, err := f.db.Users().GetByID(ctx, viewer.UserID)
	if err != nil {
		t.Fatal(err)
	}
	h, err := f.db.Hosts().GetByID(ctx, f.dbA.ID)
	if err != nil {
		t.Fatal(err)
	}
	a, b := "A", "B"
	at := time.Now().UTC()
	names := map[string]string{}
	for i, r := range []struct {
		action, typ, actor, want string
		project                  *string
	}{
		{"a.user", storage.ActorTypeUser, u.ID, u.Username, &a},
		{"a.token", storage.ActorTypeAPIToken, u.ID, u.Username, &a},
		{"a.deleted", storage.ActorTypeUser, "u-gone", "u-gone", &a},
		{"a.agent", storage.ActorTypeAgent, f.dbA.AgentID, h.Hostname, &a},
		{"a.foreign", storage.ActorTypeAgent, f.dbB.AgentID, f.dbB.AgentID, &a},
		{"a.system", storage.ActorTypeSystem, "", "system", &a},
		{"b.user", storage.ActorTypeUser, u.ID, u.Username, &b},
	} {
		names[r.action] = r.want
		if err := f.db.Activities().Record(ctx, &storage.Activity{
			At: at.Add(time.Duration(i) * time.Second), ProjectID: r.project, ActorType: r.typ, ActorUser: r.actor,
			Category: storage.CategoryAgent, Action: r.action, Outcome: storage.OutcomeSuccess,
		}); err != nil {
			t.Fatal(err)
		}
	}
	check := func(what string, rows []*storage.Activity, want ...string) {
		t.Helper()
		var got []string
		for _, r := range rows {
			got = append(got, r.Action)
			if r.ActorName != names[r.Action] {
				t.Errorf("%s: %s by %q, want %q", what, r.Action, r.ActorName, names[r.Action])
			}
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", what, got, want)
		}
	}
	for actor, want := range map[string][]string{
		"":         {"a.agent", "a.deleted", "a.foreign", "a.system", "a.token", "a.user"},
		u.Username: {"a.token", "a.user"},
		u.ID:       {"a.token", "a.user"},
		"u-gone":   {"a.deleted"},
		"nobody":   nil,
	} {
		filter := storage.ActivityFilter{ActorUser: actor}
		page, err := f.svc.ListActivities.Do(ctx, viewer, &ListActivitiesRequest{Project: "A", Filter: filter, IncludeTotal: true})
		if err != nil {
			t.Fatal(err)
		}
		check("actor "+actor, page.Items, want...)
		if *page.Total != int64(len(want)) {
			t.Errorf("actor %s: total %d, want %d", actor, *page.Total, len(want))
		}
	}
	exp, err := f.svc.ExportActivities.Do(ctx, viewer, &ExportActivitiesRequest{
		Project: "A", Format: "csv", Filter: storage.ActivityFilter{ActorUser: u.Username, Categories: []string{storage.CategoryAgent}},
	})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := exp.Next(ctx)
	if err != nil {
		t.Fatal(err)
	}
	check("export", rows, "a.token", "a.user")
}

// An export is audited under its project (the server-wide one under
// none) with the filter it ran, and refuses an unknown format.
func TestExportActivitiesAudits(t *testing.T) {
	f := newJobFixture(t)
	ctx := context.Background()
	rec := activity.New(f.db)
	activity.SetRecorder(rec)
	t.Cleanup(func() { activity.SetRecorder(nil) })

	if _, err := f.svc.ExportActivities.Do(ctx, f.callers["viewer"], &ExportActivitiesRequest{
		Project: "A", Format: "csv", Filter: storage.ActivityFilter{Outcome: "denied"},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.ExportAllActivities.Do(ctx, f.callers["global-admin"], &ExportAllActivitiesRequest{Format: "jsonl"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.ExportActivities.Do(ctx, f.callers["viewer"], &ExportActivitiesRequest{Project: "A", Format: "xml"}); KindOf(err) != apierror.CodeInvalidArgument {
		t.Fatalf("xml export: %v", err)
	}
	rec.Close()
	rows, _, err := f.db.Activities().List(ctx, storage.AllHosts(), storage.ActivityFilter{Actions: []string{"activities.export"}, Outcome: storage.OutcomeSuccess})
	if err != nil {
		t.Fatal(err)
	}
	var project, global bool
	for _, r := range rows {
		switch {
		case r.ProjectID != nil && *r.ProjectID == "A":
			project = r.TargetType == "activities" && r.TargetID == "A" && strings.Contains(r.Meta, `"outcome":"denied"`) &&
				strings.Contains(r.Meta, `"format":"csv"`)
		case r.ProjectID == nil:
			global = r.TargetID == "all" && r.Category == storage.CategoryAdmin
		}
	}
	if !project || !global {
		t.Fatalf("export rows: %+v", rows)
	}
}

// host_logs reads the window of the host's agent and the project's
// forwarding level, and hands the request to the relay first.
func TestHostLogs(t *testing.T) {
	f := newJobFixture(t)
	ctx := context.Background()
	req := &HostLogsRequest{Project: "A", HostID: f.dbA.ID}
	res, err := f.svc.HostLogs.Do(ctx, f.callers["admin"], req)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Entries) != 1 || res.Entries[0].Message != "line of ag-db-a" || !res.Streaming || res.Level == "" || res.Relayed {
		t.Fatalf("logs = %+v", res)
	}
	var offered string
	req.Relay = func(agentID string) bool { offered = agentID; return true }
	res, err = f.svc.HostLogs.Do(ctx, f.callers["admin"], req)
	if err != nil || !res.Relayed || offered != f.dbA.AgentID || res.Entries != nil {
		t.Fatalf("relayed = %+v, %v (offered %q)", res, err, offered)
	}
	offered = ""
	if _, err := f.svc.HostLogs.Do(ctx, f.callers["operator"], req); !Refused(err) || offered != "" {
		t.Fatalf("operator: %v, relay offered %q", err, offered)
	}
}

// A finished transfer's activity row carries its outcome; a nil
// TransferAudit records nothing.
func TestTransferAuditFinished(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	rec := activity.New(f.db)
	at := time.Now().UTC()
	ft := &storage.FileTransfer{
		ID: "t1", ProjectID: "A", HostID: f.dbA.ID, UserID: "u-a-viewer", Status: storage.TransferStatusFailed,
		BytesTransferred: 7, ErrorMessage: "boom", FinishedAt: &at,
	}
	var none *TransferAudit
	none.Finished(ft, "download.file", "/etc/x", nil)
	none.By(&Caller{}).Finished(ft, "download.file", "/etc/x", nil)
	audit := NewTransferAudit(rec)
	audit.Finished(ft, "download.archive", "/etc", map[string]any{"format": "zip"})
	token := authz.Principal{UserID: ft.UserID, Token: true, TokenID: "tok-1"}
	audit.By(&Caller{Principal: token, IP: "192.0.2.7"}).Finished(ft, "download.file", "/etc/x", nil)
	rec.Close()
	rows, _, err := f.db.Activities().List(ctx, storage.AllHosts(), storage.ActivityFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %d", len(rows))
	}
	r, byToken := rows[0], rows[1]
	if r.Action != "download.archive" {
		r, byToken = byToken, r
	}
	if byToken.ActorType != storage.ActorTypeAPIToken || byToken.ActorTokenID != "tok-1" || byToken.ActorIP != "192.0.2.7" || byToken.ActorUser != ft.UserID {
		t.Errorf("by a token: %+v", byToken)
	}
	if r.Action != "download.archive" || r.Outcome != storage.OutcomeError || r.Error != "boom" || r.TargetType != "host" || r.TargetID != f.dbA.ID ||
		r.TargetLabel != "/etc" || r.ActorUser != "u-a-viewer" || *r.ProjectID != "A" ||
		!strings.Contains(r.Meta, `"format":"zip"`) || !strings.Contains(r.Meta, `"transfer_id":"t1"`) {
		t.Fatalf("row = %+v", r)
	}
}

package api

import (
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/logingest"
	"github.com/WangYihang/Platypus/internal/resumable"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// The resumable-job, activity and host-log routes carry authentication
// only; their operations decide (#441 batch 4). These tests pin that
// the decisions and denial bodies for the builtin roles are the ones
// the removed middleware (RequireProjectRole, RequireGlobalRole) and
// the handlers' own checks gave: TestJobActivityLogRoutes_DenialsMatchMiddleware
// passes against the code from before the migration too.

// setupJobActivityAuthzEnv is setupHostAuthzEnv's project, members and
// second project with the batch-4 routes mounted, plus a job and a
// schedule in the second project.
func setupJobActivityAuthzEnv(t *testing.T) (*hostAuthzEnv, *storage.ResumableJob, *storage.ResumableJobSchedule) {
	t.Helper()
	e := setupHostAuthzEnv(t)
	db := e.fixture.DB
	ctx := context.Background()
	runner := resumable.New(db, twoSegmentInvoker{}, nil,
		resumable.WithConfig(resumable.Config{DefaultPause: time.Millisecond}),
		resumable.WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))))
	hub := logingest.New(logingest.Options{}, func(context.Context, logingest.Labels, *v2pb.LogRecord) {})
	r := gin.New()
	RegisterV1ResumableJobRoutes(r, NewResumableJobsHandler(db, runner), e.fixture.RBAC)
	RegisterV1ActivitiesRoutes(r, NewActivitiesHandler(db), e.fixture.RBAC)
	RegisterV1HostLogsRoutes(r, NewHostLogsHandler(db, hub), e.fixture.RBAC)
	e.srv = httptest.NewServer(r)
	t.Cleanup(e.srv.Close)

	now := time.Now().UnixMilli()
	job := &storage.ResumableJob{
		ID: "job-other", ProjectID: e.otherPID, HostID: e.otherHost, AgentID: e.otherAgent,
		PluginID: "p", Method: "m", RequestJSON: `{}`, State: storage.ResumableStateRunning,
		CreatedAt: now, UpdatedAt: now, NextRunAt: now + 3_600_000,
	}
	if err := db.ResumableJobs().Create(ctx, job); err != nil {
		t.Fatal(err)
	}
	sched := &storage.ResumableJobSchedule{
		ID: "sched-other", ProjectID: e.otherPID, PluginID: "p", Method: "m", RequestJSON: `{}`,
		PauseMs: 1, Every: "daily", Enabled: true, NextRunAt: now + 3_600_000, CreatedAt: now,
	}
	if err := db.ResumableJobs().CreateSchedule(ctx, sched); err != nil {
		t.Fatal(err)
	}
	return e, job, sched
}

func TestJobActivityLogRoutes_DenialsMatchMiddleware(t *testing.T) {
	e, otherJob, otherSched := setupJobActivityAuthzEnv(t)
	pid := e.fixture.ProjectID
	proj := "/api/v1/projects/" + pid
	jobs, scheds := proj+"/resumable-jobs", proj+"/resumable-job-schedules"
	start := `{"agent_id":"` + e.fixture.AgentID + `","plugin_id":"p","method":"m"}`
	sched := `{"agent_id":"` + e.fixture.AgentID + `","plugin_id":"p","method":"m","every":"daily"}`
	jobNotFound, schedNotFound := `{"error":"job not found"}`, `{"error":"schedule not found"}`
	var cases []routeCase

	// Reads: viewer.
	for _, p := range []string{jobs, scheds, proj + "/activities", proj + "/activities/export"} {
		cases = append(cases,
			routeCase{role: "viewer", method: "GET", path: p, status: 200},
			routeCase{role: "non-member", method: "GET", path: p, status: 403, want: deniedProjectRole},
			routeCase{role: "", method: "GET", path: p, status: 401},
		)
	}
	cases = append(cases,
		routeCase{role: "global-admin", method: "GET", path: "/api/v1/projects/nope/resumable-jobs", status: 404, want: `{"error":"project not found"}`},
		routeCase{role: "global-admin", method: "GET", path: "/api/v1/projects/nope/activities", status: 404, want: `{"error":"project not found"}`},
		routeCase{role: "viewer", method: "GET", path: jobs + "/nope", status: 404, want: jobNotFound},
		routeCase{role: "viewer", method: "GET", path: jobs + "/" + otherJob.ID, status: 404, want: jobNotFound},
		routeCase{role: "global-admin", method: "GET", path: jobs + "/" + otherJob.ID, status: 404, want: jobNotFound},
		routeCase{role: "non-member", method: "GET", path: jobs + "/nope", status: 403, want: deniedProjectRole},
		routeCase{role: "viewer", method: "GET", path: proj + "/activities?from=junk", status: 400},
	)

	// Mutations: operator.
	for _, rt := range []struct{ method, path, body string }{
		{"POST", jobs, start},
		{"POST", jobs + "/nope/cancel", ""},
		{"POST", scheds, sched},
		{"DELETE", scheds + "/nope", ""},
	} {
		cases = append(cases,
			routeCase{role: "viewer", method: rt.method, path: rt.path, body: rt.body, status: 403, want: deniedProjectRole},
			routeCase{role: "non-member", method: rt.method, path: rt.path, body: rt.body, status: 403, want: deniedProjectRole},
			routeCase{role: "", method: rt.method, path: rt.path, body: rt.body, status: 401},
		)
	}
	needsUpgrade := `{"code":"needs_agent_upgrade","error":"needs agent upgrade: missing feature plugin_continuation"}`
	cases = append(cases,
		routeCase{role: "operator", method: "POST", path: jobs, body: start, status: 409, want: needsUpgrade},
		routeCase{role: "admin", method: "POST", path: jobs, body: start, status: 409, want: needsUpgrade},
		routeCase{role: "global-admin", method: "POST", path: jobs, body: start, status: 409, want: needsUpgrade},
		routeCase{role: "operator", method: "POST", path: jobs, body: `{"plugin_id":"p"}`, status: 400,
			want: `{"error":"agent_id, plugin_id and method are required"}`},
		routeCase{role: "operator", method: "POST", path: jobs, body: `{"agent_id":"` + e.otherAgent + `","plugin_id":"p","method":"m"}`,
			status: 403, want: `{"error":"agent ` + e.otherAgent + ` not in project"}`},
		routeCase{role: "global-admin", method: "POST", path: jobs, body: `{"agent_id":"ghost","plugin_id":"p","method":"m"}`,
			status: 403, want: `{"error":"agent ghost not in project"}`},
		routeCase{role: "operator", method: "POST", path: jobs + "/nope/cancel", status: 404, want: jobNotFound},
		routeCase{role: "operator", method: "POST", path: jobs + "/" + otherJob.ID + "/cancel", status: 404, want: jobNotFound},
		routeCase{role: "global-admin", method: "POST", path: jobs + "/" + otherJob.ID + "/cancel", status: 404, want: jobNotFound},
		routeCase{role: "operator", method: "POST", path: scheds, body: sched, status: 201},
		routeCase{role: "operator", method: "POST", path: scheds, body: `{"plugin_id":"p","method":"m","every":"monthly"}`, status: 400,
			want: `{"error":"every must be once, hourly, daily or weekly"}`},
		routeCase{role: "operator", method: "POST", path: scheds, body: `{"agent_id":"ghost","plugin_id":"p","method":"m","every":"daily"}`,
			status: 403, want: `{"error":"agent ghost not in project"}`},
		routeCase{role: "operator", method: "DELETE", path: scheds + "/nope", status: 404, want: schedNotFound},
		routeCase{role: "admin", method: "DELETE", path: scheds + "/" + otherSched.ID, status: 404, want: schedNotFound},
		routeCase{role: "global-admin", method: "DELETE", path: scheds + "/" + otherSched.ID, status: 404, want: schedNotFound},
	)

	// The global activity log: global admins.
	for _, p := range []string{"/api/v1/activities", "/api/v1/activities/export"} {
		cases = append(cases,
			routeCase{role: "admin", method: "GET", path: p, status: 403, want: `{"error":"insufficient role"}`},
			routeCase{role: "viewer", method: "GET", path: p, status: 403, want: `{"error":"insufficient role"}`},
			routeCase{role: "global-admin", method: "GET", path: p, status: 200},
			routeCase{role: "", method: "GET", path: p, status: 401},
		)
	}

	// Host logs: project admins.
	logs := proj + "/hosts/" + e.hostID + "/logs"
	cases = append(cases,
		routeCase{role: "viewer", method: "GET", path: logs, status: 403, want: deniedProjectRole},
		routeCase{role: "operator", method: "GET", path: logs, status: 403, want: deniedProjectRole},
		routeCase{role: "non-member", method: "GET", path: logs, status: 403, want: deniedProjectRole},
		routeCase{role: "admin", method: "GET", path: logs, status: 200},
		routeCase{role: "global-admin", method: "GET", path: logs, status: 200},
		routeCase{role: "admin", method: "GET", path: proj + "/hosts/" + e.otherHost + "/logs", status: 404, want: `{"error":"host not found"}`},
		routeCase{role: "global-admin", method: "GET", path: proj + "/hosts/" + e.otherHost + "/logs", status: 404, want: `{"error":"host not found"}`},
		routeCase{role: "global-admin", method: "GET", path: "/api/v1/projects/nope/hosts/" + e.hostID + "/logs", status: 404, want: `{"error":"project not found"}`},
		routeCase{role: "", method: "GET", path: logs, status: 401},
	)
	e.check(t, cases)
}

// A project's listing with include_global merges the project-less rows
// the caller may see: a member's own, every one for a global admin
// (the merge used to show every member all of them).
func TestActivityRoutes_GlobalRowsVisibility(t *testing.T) {
	e, _, _ := setupJobActivityAuthzEnv(t)
	ctx := context.Background()
	db := e.fixture.DB
	viewer, err := db.Users().GetByUsername(ctx, "hz-viewer")
	if err != nil {
		t.Fatal(err)
	}
	for _, actor := range []string{viewer.ID, "someone-else"} {
		if err := db.Activities().Record(ctx, &storage.Activity{
			At: time.Now().UTC(), ActorType: storage.ActorTypeUser, ActorUser: actor,
			Category: storage.CategoryAuth, Action: "user.login", Outcome: storage.OutcomeSuccess,
		}); err != nil {
			t.Fatal(err)
		}
	}
	path := "/api/v1/projects/" + e.fixture.ProjectID + "/activities?include_global=true&include_total=true"
	for role, want := range map[string]string{"viewer": `"total":1`, "admin": `"total":0`, "global-admin": `"total":2`} {
		status, body := e.call(t, role, "GET", path, "")
		if status != 200 || !strings.Contains(body, want) {
			t.Errorf("%s: %d %s, want %s", role, status, body, want)
		}
	}
}

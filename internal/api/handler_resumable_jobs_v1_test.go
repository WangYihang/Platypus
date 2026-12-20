package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/resumable"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// twoSegmentInvoker completes every job in two segments.
type twoSegmentInvoker struct{}

func (twoSegmentInvoker) InvokeSegment(_ context.Context, seg resumable.Segment) (*resumable.SegmentResult, error) {
	if seg.Token == "" {
		return &resumable.SegmentResult{
			Result:       []byte(`{"n":1,"continuation":{"token":"a"}}`),
			Continuation: &resumable.Continuation{Token: "a", Progress: &resumable.Progress{Done: 1, Total: 2}},
		}, nil
	}
	return &resumable.SegmentResult{Result: []byte(`{"n":2}`)}, nil
}

func resumableTestSetup(t *testing.T) (*gin.Engine, *storage.DB, *resumable.Runner) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	rbac := NewRBAC(db, NewTokenVerifier(db, optoken.NewCache(64, 30*time.Second)))
	runner := resumable.New(db, twoSegmentInvoker{}, nil,
		resumable.WithConfig(resumable.Config{DefaultPause: time.Millisecond}),
		resumable.WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))))
	r := gin.New()
	RegisterV1ResumableJobRoutes(r, NewResumableJobsHandler(db, runner), rbac)
	return r, db, runner
}

func TestResumableJobs_Lifecycle(t *testing.T) {
	r, db, runner := resumableTestSetup(t)
	ctx := context.Background()
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	viewer := seedUserForAPITest(t, db, "vic", user.RoleViewer)
	proj := seedProjectForAPITest(t, db, "prod", admin)
	other := seedProjectForAPITest(t, db, "other", admin)
	_ = db.Projects().AddMember(ctx, proj.ID, viewer.ID, user.RoleViewer)
	host, err := db.Hosts().Upsert(ctx, &storage.HostIdentity{
		ProjectID: proj.ID, MachineID: "m1", Fingerprint: "fp1", Hostname: "web-1",
		SeenAt: time.Now(), AgentID: "agent-1", InitialApproval: storage.HostApprovalApproved,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = db.Hosts().Upsert(ctx, &storage.HostIdentity{
		ProjectID: other.ID, MachineID: "m2", Fingerprint: "fp2", Hostname: "x",
		SeenAt: time.Now(), AgentID: "agent-other", InitialApproval: storage.HostApprovalApproved,
	})
	tok := mintBearerForUserID(t, db, admin.ID, user.RoleAdmin)
	vtok := mintBearerForUserID(t, db, viewer.ID, user.RoleViewer)
	base := "/api/v1/projects/" + proj.ID + "/resumable-jobs"
	body := map[string]any{
		"agent_id": "agent-1", "plugin_id": "com.example.scan", "method": "scan",
		"request": map[string]any{"root": "/srv"},
	}

	// Validation and permission checks.
	if w := probeReqWithPath(r, "POST", base, vtok, body); w.Code != http.StatusForbidden {
		t.Fatalf("viewer start = %d", w.Code)
	}
	bad := map[string]any{"agent_id": "agent-1", "plugin_id": "p", "method": "m", "request": []int{1}}
	if w := probeReqWithPath(r, "POST", base, tok, bad); w.Code != http.StatusBadRequest {
		t.Fatalf("array request = %d %s", w.Code, w.Body)
	}
	cross := map[string]any{"agent_id": "agent-other", "plugin_id": "p", "method": "m"}
	if w := probeReqWithPath(r, "POST", base, tok, cross); w.Code != http.StatusForbidden {
		t.Fatalf("cross-project agent = %d", w.Code)
	}
	neg := map[string]any{"agent_id": "agent-1", "plugin_id": "p", "method": "m", "pause_ms": -1}
	if w := probeReqWithPath(r, "POST", base, tok, neg); w.Code != http.StatusBadRequest {
		t.Fatalf("negative pause = %d", w.Code)
	}

	// A legacy agent (advertised nothing, #406) is refused up front.
	w := probeReqWithPath(r, "POST", base, tok, body)
	if w.Code != http.StatusConflict ||
		!strings.Contains(w.Body.String(), `"code":"needs_agent_upgrade"`) ||
		!strings.Contains(w.Body.String(), "needs agent upgrade: missing feature plugin_continuation") {
		t.Fatalf("start on legacy agent = %d %s", w.Code, w.Body)
	}
	if err := db.Hosts().SetAgentSupport(ctx, "agent-1", &plugincompat.Advertisement{
		Features: []string{plugincompat.FeatureContinuation},
	}); err != nil {
		t.Fatal(err)
	}

	// Start.
	w = probeReqWithPath(r, "POST", base, tok, body)
	if w.Code != http.StatusCreated {
		t.Fatalf("start = %d %s", w.Code, w.Body)
	}
	var job ResumableJobResponse
	_ = json.Unmarshal(w.Body.Bytes(), &job)
	if job.State != "running" || job.HostID != host.ID || string(job.Request) != `{"root":"/srv"}` {
		t.Fatalf("job = %+v", job)
	}

	// Duplicate → 409 naming the active job.
	w = probeReqWithPath(r, "POST", base, tok, body)
	if w.Code != http.StatusConflict {
		t.Fatalf("duplicate = %d", w.Code)
	}
	var conflict map[string]string
	_ = json.Unmarshal(w.Body.Bytes(), &conflict)
	if conflict["active_job_id"] != job.ID {
		t.Fatalf("conflict = %v", conflict)
	}

	// Drive to completion.
	for i := 0; i < 2; i++ {
		time.Sleep(2 * time.Millisecond)
		runner.Tick(ctx)
		runner.Wait()
	}

	// Viewer can read; the result is included on GET.
	w = probeReqWithPath(r, "GET", base+"/"+job.ID, vtok, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("get = %d", w.Code)
	}
	var got ResumableJobResponse
	_ = json.Unmarshal(w.Body.Bytes(), &got)
	if got.State != "done" || got.Segments != 2 || string(got.Result) != `{"n":2}` || got.Progress.Done != 2 {
		t.Fatalf("got = %+v result=%s", got, got.Result)
	}

	w = probeReqWithPath(r, "GET", base+"?agent_id=agent-1&state=done", vtok, nil)
	var list struct{ Jobs []ResumableJobResponse }
	_ = json.Unmarshal(w.Body.Bytes(), &list)
	if w.Code != http.StatusOK || len(list.Jobs) != 1 || list.Jobs[0].Result != nil {
		t.Fatalf("list = %d %s", w.Code, w.Body)
	}

	// Cancel: finished → 409; active → 200; other project → 404.
	if w := probeReqWithPath(r, "POST", base+"/"+job.ID+"/cancel", tok, nil); w.Code != http.StatusConflict {
		t.Fatalf("cancel finished = %d", w.Code)
	}
	w = probeReqWithPath(r, "POST", base, tok, body)
	_ = json.Unmarshal(w.Body.Bytes(), &job)
	if w := probeReqWithPath(r, "POST", "/api/v1/projects/"+other.ID+"/resumable-jobs/"+job.ID+"/cancel", tok, nil); w.Code != http.StatusNotFound {
		t.Fatalf("cross-project cancel = %d", w.Code)
	}
	if w := probeReqWithPath(r, "POST", base+"/"+job.ID+"/cancel", vtok, nil); w.Code != http.StatusForbidden {
		t.Fatalf("viewer cancel = %d", w.Code)
	}
	w = probeReqWithPath(r, "POST", base+"/"+job.ID+"/cancel", tok, nil)
	_ = json.Unmarshal(w.Body.Bytes(), &got)
	if w.Code != http.StatusOK || got.State != "cancelled" {
		t.Fatalf("cancel = %d %s", w.Code, w.Body)
	}
	if w := probeReqWithPath(r, "GET", base+"/nope", tok, nil); w.Code != http.StatusNotFound {
		t.Fatalf("missing = %d", w.Code)
	}
}

func TestResumableJobs_Schedules(t *testing.T) {
	r, db, _ := resumableTestSetup(t)
	ctx := context.Background()
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	proj := seedProjectForAPITest(t, db, "prod", admin)
	_, _ = db.Hosts().Upsert(ctx, &storage.HostIdentity{
		ProjectID: proj.ID, MachineID: "m1", Fingerprint: "fp1", Hostname: "web-1",
		SeenAt: time.Now(), AgentID: "agent-1", InitialApproval: storage.HostApprovalApproved,
	})
	tok := mintBearerForUserID(t, db, admin.ID, user.RoleAdmin)
	base := "/api/v1/projects/" + proj.ID + "/resumable-job-schedules"

	if w := probeReqWithPath(r, "POST", base, tok, map[string]any{
		"plugin_id": "p", "method": "m", "every": "monthly",
	}); w.Code != http.StatusBadRequest {
		t.Fatalf("bad every = %d", w.Code)
	}
	if w := probeReqWithPath(r, "POST", base, tok, map[string]any{
		"agent_id": "ghost", "plugin_id": "p", "method": "m", "every": "daily",
	}); w.Code != http.StatusForbidden {
		t.Fatalf("unknown agent = %d", w.Code)
	}
	// ConfigAudit requests are validated against the typed proto by
	// the production invoker; the fake one only checks JSON shape.
	w := probeReqWithPath(r, "POST", base, tok, map[string]any{
		"agent_id": "agent-1", "plugin_id": "p", "method": "m", "every": "weekly",
		"request": map[string]any{"x": 1},
	})
	if w.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", w.Code, w.Body)
	}
	var sc ResumableScheduleResponse
	_ = json.Unmarshal(w.Body.Bytes(), &sc)
	if sc.Every != "weekly" || !sc.Enabled || sc.PauseMs <= 0 || sc.NextRunAtMs == 0 {
		t.Fatalf("schedule = %+v", sc)
	}
	// Project-wide schedule.
	if w := probeReqWithPath(r, "POST", base, tok, map[string]any{
		"plugin_id": "p", "method": "m", "every": "once",
	}); w.Code != http.StatusCreated {
		t.Fatalf("project-wide = %d", w.Code)
	}

	w = probeReqWithPath(r, "GET", base+"?agent_id=agent-1", tok, nil)
	var list struct{ Schedules []ResumableScheduleResponse }
	_ = json.Unmarshal(w.Body.Bytes(), &list)
	if len(list.Schedules) != 2 {
		t.Fatalf("list = %s", w.Body)
	}
	if w := probeReqWithPath(r, "DELETE", base+"/"+sc.ID, tok, nil); w.Code != http.StatusNoContent {
		t.Fatalf("delete = %d", w.Code)
	}
	if w := probeReqWithPath(r, "DELETE", base+"/"+sc.ID, tok, nil); w.Code != http.StatusNotFound {
		t.Fatalf("delete again = %d", w.Code)
	}
}

func TestConfigAuditCompletionHook_PersistsAudit(t *testing.T) {
	_, db, _ := resumableTestSetup(t)
	ctx := context.Background()
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	proj := seedProjectForAPITest(t, db, "prod", admin)
	host, _ := db.Hosts().Upsert(ctx, &storage.HostIdentity{
		ProjectID: proj.ID, MachineID: "m1", Fingerprint: "fp1", Hostname: "web-1",
		SeenAt: time.Now(), AgentID: "agent-1", InitialApproval: storage.HostApprovalApproved,
	})
	job := &storage.ResumableJob{
		ID: "j1", ProjectID: proj.ID, HostID: host.ID, AgentID: "agent-1",
		PluginID: resumable.ConfigAuditPluginID, Method: resumable.ConfigAuditMethod,
		RequestJSON: `{}`, State: storage.ResumableStateDone,
		CreatedAt: 1_700_000_000_000, FinishedAt: 1_700_000_090_000,
		Result: []byte(`{"leaks":[{"id":"l1","auditor_id":"webapp","category":"webapp","risk":"high",
			"title":"t","location":"/srv/.env:1","match":"AKIA****WXYZ"}],
			"auditors":[{"id":"webapp","category":"webapp","status":"ok","leak_count":1}],
			"started_at_unix":"1700000085","elapsed_ms":"5000"}`),
	}
	if err := operations.ConfigAuditCompletionHook(db)(ctx, job); err != nil {
		t.Fatalf("hook: %v", err)
	}
	audit, leaks, err := db.ConfigAudits().LatestForHost(ctx, host.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(leaks) != 1 || audit.RiskCounts.High != 1 || audit.StartedAtUnix != 1_700_000_000 || audit.ElapsedMs != 90_000 {
		t.Fatalf("audit = %+v leaks=%d", audit, len(leaks))
	}
}

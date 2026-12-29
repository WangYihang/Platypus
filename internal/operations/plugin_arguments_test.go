package operations

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/resumable"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/pgtest"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// argumentCalls are calls with arguments that the server refuses, and the same
// calls without them.
var argumentCalls = []struct{ plugin, method, refused, fine string }{
	{"com.platypus.sys-file-caps-linux", "list_file_caps", `{"roots":["/usr/bin"]}`, `{"include_allowlisted":true}`},
	{"com.platypus.sys-systemd-linux", "list_units", `{"pattern":"-x"}`, `{"unit_type":"service"}`},
}

// argumentFixture is a server with one agent, which counts its plugin calls.
type argumentFixture struct {
	*fixture
	runner *resumable.Runner
	calls  atomic.Int32
	caller *Caller
}

func newArgumentFixture(t *testing.T, db *storage.DB) *argumentFixture {
	t.Helper()
	f := &argumentFixture{fixture: newFixtureOn(t, db)}
	links := fakeAgents(t, func(string, *v2pb.RpcRequest) *v2pb.RpcResponse {
		f.calls.Add(1)
		return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_PluginCall{PluginCall: &v2pb.PluginCallResponse{Payload: []byte(`{}`)}}}
	}, f.dbA.AgentID)
	if err := db.Hosts().SetAgentSupport(t.Context(), f.dbA.AgentID, &plugincompat.Advertisement{Features: []string{plugincompat.FeatureContinuation}}); err != nil {
		t.Fatal(err)
	}
	inv := resumable.NewRPCInvoker(links)
	f.runner = resumable.New(db, inv, inv, resumable.WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))))
	f.svc = New(Deps{DB: db, Links: links, Resumable: f.runner})
	f.runner.SetScheduledStart(f.svc.ScheduledStart)
	f.runner.SetMayRun(f.svc.JobMayRun)
	f.caller = f.roleCaller(t, "only-rpc", authz.RPCInvoke)
	return f
}

func (f *argumentFixture) tick() {
	f.runner.Tick(context.Background())
	f.runner.Wait()
}

func eachDatabase(t *testing.T, test func(*testing.T, *storage.DB)) {
	t.Helper()
	for name, open := range map[string]func(*testing.T) (*storage.DB, error){
		"sqlite": func(*testing.T) (*storage.DB, error) { return storage.Open(":memory:") },
		"postgres": func(t *testing.T) (*storage.DB, error) {
			if pgtest.Skipped() {
				t.Skip("without PostgreSQL")
			}
			return storage.OpenURL(pgtest.NewDatabase(t, ""))
		},
	} {
		t.Run(name, func(t *testing.T) {
			db, err := open(t)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = db.Close() })
			test(t, db)
		})
	}
}

// Each way to name a plugin method checks the arguments, after the permission,
// and stores nothing that it refuses.
func TestGenericPluginCallsCheckArguments(t *testing.T) {
	eachDatabase(t, func(t *testing.T, db *storage.DB) {
		f := newArgumentFixture(t, db)
		ctx := t.Context()
		ways := map[string]func(c *Caller, plugin, method, payload string) error{
			"call": func(c *Caller, plugin, method, payload string) error {
				_, err := f.svc.BulkPluginCall.Do(ctx, c, &BulkPluginCallRequest{
					BulkRequest: BulkRequest{Project: "A", Agents: []string{f.dbA.AgentID}}, PluginID: plugin, Method: method, Payload: []byte(payload),
				})
				return err
			},
			"job": func(c *Caller, plugin, method, payload string) error {
				_, err := f.svc.StartResumableJob.Do(ctx, c, &StartResumableJobRequest{
					Project: "A", AgentID: f.dbA.AgentID, PluginID: plugin, Method: method, Request: json.RawMessage(payload),
				})
				return err
			},
			"schedule": func(c *Caller, plugin, method, payload string) error {
				_, err := f.svc.CreateResumableSchedule.Do(ctx, c, &CreateResumableScheduleRequest{
					Project: "A", AgentID: f.dbA.AgentID, PluginID: plugin, Method: method, Request: json.RawMessage(payload), Every: "daily",
				})
				return err
			},
		}
		for _, call := range argumentCalls {
			for via, do := range ways {
				for _, c := range []*Caller{f.caller, f.callers["global-admin"]} {
					if err := do(c, call.plugin, call.method, call.refused); KindOf(err) != apierror.CodeInvalidArgument {
						t.Errorf("%s by %s as %s: %v, want invalid", call.method, c.Username, via, err)
					}
				}
				if err := do(f.callers["viewer"], call.plugin, call.method, call.refused); KindOf(err) != apierror.CodeForbidden {
					t.Errorf("%s by a viewer as %s: %v, want forbidden", call.method, via, err)
				}
			}
		}
		f.tick()
		if n := f.calls.Load(); n != 0 {
			t.Fatalf("the agent got %d calls", n)
		}
		schedules, err := db.ResumableJobs().ListSchedules(ctx, storage.AllHosts(), "A", "")
		if err != nil || len(schedules) != 0 {
			t.Fatalf("schedules = %d, %v", len(schedules), err)
		}
		for _, call := range argumentCalls {
			for via, do := range ways {
				if err := do(f.caller, call.plugin, call.method, call.fine); err != nil {
					t.Errorf("%s as %s: %v", call.method, via, err)
				}
			}
		}
	})
}

// What an earlier version stored is checked too: the schedule ends with the
// reason, and the job fails without another attempt.
func TestStoredPluginCallsCheckArguments(t *testing.T) {
	eachDatabase(t, func(t *testing.T, db *storage.DB) {
		f := newArgumentFixture(t, db)
		ctx, now := t.Context(), time.Now().UnixMilli()
		for _, call := range argumentCalls {
			for id, target := range map[string]string{"one-" + call.method: f.dbA.AgentID, "all-" + call.method: ""} {
				if err := db.ResumableJobs().CreateSchedule(ctx, &storage.ResumableJobSchedule{
					ID: id, ProjectID: "A", AgentID: target, PluginID: call.plugin, Method: call.method, RequestJSON: call.refused,
					PauseMs: 1, Every: "daily", Enabled: true, NextRunAt: now - 1000, CreatedBy: f.caller.UserID, CreatedAt: now,
				}); err != nil {
					t.Fatal(err)
				}
			}
		}
		f.tick()
		jobs, err := db.ResumableJobs().List(ctx, storage.AllHosts(), storage.ResumableJobFilter{ProjectID: "A"})
		if err != nil || len(jobs) != 0 {
			t.Fatalf("the schedules started %d jobs, %v", len(jobs), err)
		}
		for _, call := range argumentCalls {
			for _, id := range []string{"one-" + call.method, "all-" + call.method} {
				sc, err := db.ResumableJobs().GetSchedule(ctx, id)
				if err != nil || sc.Enabled || !strings.Contains(sc.DisabledReason, call.method) {
					t.Errorf("%s = %+v, %v; want disabled with the reason", id, sc, err)
				}
			}
			if err := db.ResumableJobs().Create(ctx, &storage.ResumableJob{
				ID: call.method, ProjectID: "A", HostID: f.dbA.ID, AgentID: f.dbA.AgentID, PluginID: call.plugin, Method: call.method,
				RequestJSON: call.refused, State: storage.ResumableStateRunning, CreatedBy: f.caller.UserID, CreatedAt: now, UpdatedAt: now, NextRunAt: now,
			}); err != nil {
				t.Fatal(err)
			}
		}
		f.tick()
		for _, call := range argumentCalls {
			job, err := db.ResumableJobs().Get(ctx, call.method)
			if err != nil || job.State != storage.ResumableStateFailed || job.Error == "" {
				t.Errorf("job of %s = %+v, %v; want failed", call.method, job, err)
			}
		}
		if n := f.calls.Load(); n != 0 {
			t.Errorf("the agent got %d calls", n)
		}
	})
}

// A system-plugin method named in another spelling does not reach the host:
// an id with the system prefix but not exactly a listed method is refused, a
// mis-spelled method is refused, and nothing is stored or sent.
func TestPluginSpellingVariantsDoNotBypass(t *testing.T) {
	f := newArgumentFixture(t, mustOpen(t))
	ctx := t.Context()
	for _, v := range []struct{ plugin, method, payload string }{
		{"com.platypus.sys-file-caps-linux@1.0.1", "list_file_caps", `{"roots":["/usr/bin"]}`},
		{"com.platypus.sys-file-caps-linux", "LIST_FILE_CAPS", `{"roots":["/usr/bin"]}`},
		{"com.platypus.sys-file-caps-linux ", "list_file_caps", `{"roots":["/usr/bin"]}`},
	} {
		_, err := f.svc.BulkPluginCall.Do(ctx, f.callers["global-admin"], &BulkPluginCallRequest{
			BulkRequest: BulkRequest{Project: "A", Agents: []string{f.dbA.AgentID}}, PluginID: v.plugin, Method: v.method, Payload: []byte(v.payload),
		})
		if !Refused(err) {
			t.Errorf("%s/%s: %v, want refused", v.plugin, v.method, err)
		}
	}
	f.tick()
	if n := f.calls.Load(); n != 0 {
		t.Fatalf("the agent got %d calls", n)
	}
}

func mustOpen(t *testing.T) *storage.DB {
	t.Helper()
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

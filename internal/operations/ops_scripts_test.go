package operations

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

const cleanText = "set -e\nrm -rf /var/log/old\n"

// scripted is project A with three Linux hosts, one Windows host and a script
// that the operator saved to run every day.
type scripted struct {
	*fixture
	server *bulkServer
	script *ScriptView

	mu   sync.Mutex
	runs []*v2pb.ExecRequest
	// code is what every run exits with, now the scheduler's clock.
	code int32
	now  time.Time
}

func newScripted(t *testing.T) *scripted {
	t.Helper()
	f := &scripted{fixture: newFixtureOn(t, storagetest.OpenDB(t)), now: time.Now()}
	hosts := threeHosts(t, f.fixture)
	if err := f.db.Hosts().Approve(context.Background(), hosts[2].ID, "u-a-admin", "", f.now); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Hosts().Upsert(context.Background(), &storage.HostIdentity{
		ProjectID: "A", MachineID: "m-win", Fingerprint: "fp-win", Hostname: "win", OS: "windows", SeenAt: time.Now(), AgentID: "ag-win",
		InitialApproval: storage.HostApprovalApproved,
	}); err != nil {
		t.Fatal(err)
	}
	links := fakeAgents(t, func(_ string, req *v2pb.RpcRequest) *v2pb.RpcResponse {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.runs = append(f.runs, req.GetExec())
		return execReply(f.code, "ok")
	}, append(agentsOf(hosts), "ag-win")...)
	f.server = newBulkServer(f.db, links, "s/1", "")
	f.svc = f.server.svc
	f.svc.now = func() time.Time { return f.now }
	name, text, limit := " Clean logs ", cleanText, int64(1800)
	v, err := f.svc.CreateScript.Do(context.Background(), f.callers["operator"], &CreateScriptRequest{Project: "A", ScriptFields: ScriptFields{
		Name: &name, Text: &text, TimeoutSec: &limit, Schedule: &storage.Schedule{Every: storage.EveryDay, At: "03:00", TimeZone: "UTC"},
	}})
	if err != nil || v.Name != "Clean logs" || v.Interpreter != "bash" || v.NextRunAtMs <= f.now.UnixMilli() || v.UpdatedByName != "a-operator" {
		t.Fatalf("created %+v, %v", v, err)
	}
	f.script = v
	return f
}

func (f *scripted) named() ScriptRequest { return ScriptRequest{Project: "A", ID: f.script.ID} }

func (f *scripted) get(t *testing.T) *ScriptView {
	t.Helper()
	req := f.named()
	v, err := f.svc.GetScript.Do(context.Background(), f.callers["operator"], &req)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// due moves the clock to late after the next run and has the scheduler look.
func (f *scripted) due(t *testing.T, late time.Duration) *ScriptView {
	t.Helper()
	f.now = time.UnixMilli(f.get(t).NextRunAtMs).Add(late)
	if err := f.svc.startDueScripts(context.Background()); err != nil {
		t.Fatal(err)
	}
	return f.get(t)
}

// Everything needs hosts:exec in the script's own project.
func TestScriptPermissions(t *testing.T) {
	f := newScripted(t)
	ctx, name, text := context.Background(), "x", "true"
	calls := map[string]func(c *Caller, project string) error{
		"list": func(c *Caller, p string) error {
			_, err := f.svc.ListScripts.Do(ctx, c, &ListScriptsRequest{Project: p})
			return err
		},
		"create": func(c *Caller, p string) error {
			_, err := f.svc.CreateScript.Do(ctx, c, &CreateScriptRequest{Project: p, ScriptFields: ScriptFields{Name: &name, Text: &text}})
			return err
		},
		"get": func(c *Caller, p string) error {
			_, err := f.svc.GetScript.Do(ctx, c, &ScriptRequest{Project: p, ID: f.script.ID})
			return err
		},
		"update": func(c *Caller, p string) error {
			_, err := f.svc.UpdateScript.Do(ctx, c, &UpdateScriptRequest{ScriptRequest: ScriptRequest{Project: p, ID: f.script.ID}, Revision: f.script.Revision})
			return err
		},
		"run": func(c *Caller, p string) error {
			_, err := f.svc.RunScript.Do(ctx, c, &RunScriptRequest{ScriptRequest: ScriptRequest{Project: p, ID: f.script.ID}})
			return err
		},
		"delete": func(c *Caller, p string) error {
			_, err := f.svc.DeleteScript.Do(ctx, c, &ScriptRequest{Project: p, ID: f.script.ID})
			return err
		},
	}
	for name, call := range calls {
		for _, role := range []string{"viewer", "non-member"} {
			if err := call(f.callers[role], "A"); KindOf(err) != apierror.CodeForbidden {
				t.Errorf("%s of %s: %v", name, role, err)
			}
		}
		if name != "list" && name != "create" {
			if err := call(f.callers["global-admin"], "B"); KindOf(err) != apierror.CodeNotFound {
				t.Errorf("%s through another project: %v", name, err)
			}
		}
	}
	for _, name := range []string{"list", "create", "get", "update", "run", "delete"} {
		if err := calls[name](f.callers["operator"], "A"); err != nil {
			t.Errorf("%s of operator: %v", name, err)
		}
	}
}

func TestScriptFieldsAreChecked(t *testing.T) {
	str := func(s string) *string { return &s }
	hour := int64(3601)
	for name, fields := range map[string]ScriptFields{
		"no text":             {Text: str(" \n")},
		"long text":           {Text: str(strings.Repeat("x", maxCommandBytes+1))},
		"NUL":                 {Text: str("a\x00b")},
		"long for powershell": {Interpreter: str("powershell"), Text: str(strings.Repeat("x", maxPowerShellChars+1))},
		"interpreter":         {Interpreter: str("perl")},
		"timeout":             {TimeoutSec: &hour},
		"schedule":            {Schedule: &storage.Schedule{Every: storage.EveryDay, At: "25:00", TimeZone: "UTC"}},
	} {
		v := &storage.Script{Name: "x", Text: "true", Interpreter: "bash", TimeoutSec: 1}
		if err := fields.apply(v, time.Now()); KindOf(err) != apierror.CodeInvalidArgument {
			t.Errorf("%s: %v", name, err)
		}
	}
	v := &storage.Script{Name: "x", Unreadable: true, Interpreter: "bash", TimeoutSec: 1}
	if err := (&ScriptFields{}).apply(v, time.Now()); KindOf(err) != apierror.CodeConflict {
		t.Errorf("saving a text nobody can read: %v", err)
	}
	if err := (&ScriptFields{Text: str("a\r\nb")}).apply(v, time.Now()); err != nil || v.Text != "a\nb" {
		t.Errorf("a new text for it: %q, %v", v.Text, err)
	}
}

func TestInterpreters(t *testing.T) {
	for name, want := range map[string]string{
		"sh": "sh -c é", "bash": "bash -c é", "python3": "python3 -c é",
		"powershell": "powershell -NoProfile -NonInteractive -EncodedCommand 6QA=",
	} {
		task := execTask{Command: "é", Interpreter: name}
		command, args := task.on(&storage.Host{OS: "linux"})
		if got := strings.Join(append([]string{command}, args...), " "); got != want {
			t.Errorf("%s runs %q, want %q", name, got, want)
		}
	}
}

// A run by hand reaches the hosts of its system, its activity row has the
// text, and a retry repeats what ran with the same time limit.
func TestRunScript(t *testing.T) {
	f := newScripted(t)
	ctx, op, rows := context.Background(), f.callers["operator"], recordActivities(t, f.db)
	f.code = 1
	run, err := f.svc.RunScript.Do(ctx, op, &RunScriptRequest{ScriptRequest: f.named(), Revision: f.script.Revision})
	if err != nil || run.Title != "Clean logs" || run.ScriptID != f.script.ID || run.Scheduled {
		t.Fatalf("run %+v, %v", run, err)
	}
	if hosts := ended(t, f.db, run.ID); len(hosts) != 3 {
		t.Errorf("ran on %d hosts, want the 3 without Windows", len(hosts))
	}
	row := rows("script.run", 1)[0]
	if !strings.Contains(row.Meta+row.FullCommand, `rm -rf /var/log/old`) || row.TargetID != f.script.ID {
		t.Errorf("activity row %+v", row)
	}
	if last := f.get(t).LastRun; last == nil || last.ID != run.ID {
		t.Errorf("last run %+v", last)
	}

	other := "echo changed"
	changed, err := f.svc.UpdateScript.Do(ctx, op, &UpdateScriptRequest{ScriptRequest: f.named(), Revision: f.script.Revision, ScriptFields: ScriptFields{Text: &other}})
	if err != nil || changed.Revision != 2 || changed.NextRunAtMs != f.script.NextRunAtMs {
		t.Fatalf("changed %+v, %v", changed, err)
	}
	if _, err := f.svc.UpdateScript.Do(ctx, op, &UpdateScriptRequest{ScriptRequest: f.named(), Revision: 1}); KindOf(err) != apierror.CodeConflict {
		t.Errorf("changing an outdated one: %v", err)
	}
	if _, err := f.svc.RunScript.Do(ctx, op, &RunScriptRequest{ScriptRequest: f.named(), Revision: 1}); KindOf(err) != apierror.CodeConflict {
		t.Errorf("running an outdated one: %v", err)
	}
	for _, agents := range [][]string{{}, {"ag-web-b"}} {
		if _, err := f.svc.RunScript.Do(ctx, op, &RunScriptRequest{ScriptRequest: f.named(), Agents: agents}); KindOf(err) != apierror.CodeInvalidArgument {
			t.Errorf("running on %q: %v", agents, err)
		}
	}
	if _, err := f.svc.RunScript.Do(ctx, op, &RunScriptRequest{ScriptRequest: f.named(), Agents: []string{"ag-win"}}); KindOf(err) != apierror.CodeConflict {
		t.Errorf("running on Windows only: %v", err)
	}

	again, err := f.svc.RetryBulkTask.Do(ctx, op, &RetryBulkTaskRequest{BulkTaskRequest: BulkTaskRequest{Project: "A", ID: run.ID}})
	if err != nil || again.ScriptID != f.script.ID || again.Title != "Clean logs" || again.Scheduled {
		t.Fatalf("retry %+v, %v", again, err)
	}
	ended(t, f.db, again.ID)
	if len(f.runs) != 6 {
		t.Fatalf("%d runs, want 6", len(f.runs))
	}
	for i, r := range f.runs {
		if r.GetCommand() != "bash" || r.GetArgs()[1] != cleanText || r.GetTimeoutMs() != 1_800_000 {
			t.Errorf("run %d: %v", i, r)
		}
	}
}

// The scheduler runs a script as who saved it, leaves out what it should and
// stops when that person may no longer.
func TestScriptSchedule(t *testing.T) {
	f := newScripted(t)
	ctx, rows := context.Background(), recordActivities(t, f.db)

	v := f.due(t, time.Second)
	if v.LastRun == nil || !v.LastRun.Scheduled || v.LastRun.CreatedBy != "u-a-operator" || v.Skipped != "" {
		t.Fatalf("after the first night %+v", v)
	}
	first := v.LastRun.ID
	ended(t, f.db, first)
	var meta map[string]any
	if err := json.Unmarshal([]byte(rows("script.run", 1)[0].Meta), &meta); err != nil || meta["origin"] != string(OriginSchedule) {
		t.Errorf("activity metadata %v, %v", meta, err)
	}

	if v = f.due(t, 2*time.Hour); v.Skipped != storage.ScriptSkippedLate || v.SkippedAtMs != f.now.Add(-2*time.Hour).UnixMilli() || v.LastRun.ID != first {
		t.Errorf("two hours late %+v", v)
	}

	if err := f.db.BulkTasks().Create(ctx, &storage.BulkTask{ID: "slow", ProjectID: "A", Kind: "exec", MaxConcurrency: 1, ScriptID: v.ID, CreatedAt: 1}, "",
		[]*storage.BulkTaskHost{{HostID: "h", AgentID: "a"}}); err != nil {
		t.Fatal(err)
	}
	if v = f.due(t, time.Second); v.Skipped != storage.ScriptSkippedOverlap {
		t.Errorf("beside another run %+v", v)
	}
	if _, _, err := f.db.BulkTasks().CloseQueued(ctx, storage.AllHosts(), "slow", storage.BulkCancelled, "", "", "u-a-operator", f.now); err != nil {
		t.Fatal(err)
	}

	nowhere := storage.AlertScope{Tag: "none"}
	if _, err := f.svc.UpdateScript.Do(ctx, f.callers["operator"], &UpdateScriptRequest{ScriptRequest: f.named(), Revision: 1, ScriptFields: ScriptFields{Scope: &nowhere}}); err != nil {
		t.Fatal(err)
	}
	if v = f.due(t, time.Second); v.Skipped != storage.ScriptSkippedNoHosts || v.StoppedAtMs != 0 {
		t.Errorf("without hosts %+v", v)
	}

	if err := f.db.Projects().RemoveMember(ctx, "A", "u-a-operator"); err != nil {
		t.Fatal(err)
	}
	f.now = time.UnixMilli(v.NextRunAtMs)
	if err := f.svc.startDueScripts(ctx); err != nil {
		t.Fatal(err)
	}
	stored, err := f.db.Scripts().Get(ctx, v.ID)
	if err != nil || stored.StoppedAt != f.now.UnixMilli() || stored.NextRunAt != 0 {
		t.Fatalf("after the right was gone %+v, %v", stored, err)
	}
	back, err := f.svc.UpdateScript.Do(ctx, f.callers["admin"], &UpdateScriptRequest{ScriptRequest: f.named(), Revision: 2})
	if err != nil || back.StoppedAtMs != 0 || back.NextRunAtMs <= f.now.UnixMilli() || back.UpdatedBy != "u-a-admin" {
		t.Errorf("saved by an admin %+v, %v", back, err)
	}
}

// The schedule of a script stops when who saved it last is deleted, which the
// alert about a stopped schedule tells (internal/alerts). The script still
// says who that was.
func TestScheduleOfDeletedPersonStops(t *testing.T) {
	f := newScripted(t)
	ctx := context.Background()
	if err := f.db.Users().Delete(ctx, "u-a-operator"); err != nil {
		t.Fatal(err)
	}
	f.now = time.UnixMilli(f.script.NextRunAtMs)
	if err := f.svc.startDueScripts(ctx); err != nil {
		t.Fatal(err)
	}
	req := f.named()
	v, err := f.svc.GetScript.Do(ctx, f.callers["admin"], &req)
	if err != nil || v.StoppedAtMs != f.now.UnixMilli() || v.NextRunAtMs != 0 || v.LastRun != nil {
		t.Errorf("after they were deleted %+v, %v", v, err)
	}
	if !storage.IsDeletedName(v.UpdatedByName) || !strings.HasPrefix(v.UpdatedByName, "a-operator ") {
		t.Errorf("saved by %q", v.UpdatedByName)
	}
}

// Nothing is sent to a host that is set to look only, and the result says so: its
// agent would refuse the script. Windows is left out for its system.
func TestScriptsLeaveOutLookOnlyHosts(t *testing.T) {
	f := newScripted(t)
	ctx, op := context.Background(), f.callers["operator"]
	count := func() ScriptHosts {
		t.Helper()
		res, err := f.svc.ScriptHosts.Do(ctx, op, &ScriptHostsRequest{Project: "A", Interpreter: "bash"})
		if err != nil {
			t.Fatal(err)
		}
		return *res
	}
	before := count()
	if before.Hosts < 2 || before.LeftOut != 1 || before.LookOnly != 0 {
		t.Fatalf("before %+v", before)
	}
	hosts, err := f.db.Scripts().Hosts(ctx, storage.AllHosts(), "A", storage.AlertScope{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var agent string
	for _, h := range hosts {
		if h.OS == "linux" {
			agent = h.AgentID
		}
	}
	if err := f.db.Hosts().SetAgentSupport(ctx, agent, &plugincompat.Advertisement{Features: []string{plugincompat.FeatureLookOnly}}); err != nil {
		t.Fatal(err)
	}
	if got, want := count(), (ScriptHosts{Hosts: before.Hosts - 1, LeftOut: 1, LookOnly: 1}); got != want {
		t.Errorf("counted %+v, want %+v", got, want)
	}
	res, err := f.svc.RunScript.Do(ctx, op, &RunScriptRequest{ScriptRequest: f.named(), Agents: []string{agent}})
	if err != nil || res.FinishedAtMs == 0 || res.Codes[bulkCodeLookOnly] != 1 {
		t.Fatalf("on it alone: %+v, %v", res, err)
	}
	if h := ended(t, f.db, res.ID)[agent]; h.State != storage.BulkCancelled || h.Code != bulkCodeLookOnly {
		t.Errorf("ended %+v", h)
	}
	var c Call
	c.describeRun(&RunScriptRequest{}, ScriptHosts{Hosts: 3, LeftOut: 1, LookOnly: 2})
	if c.Meta["agents"] != 3 || c.Meta["left_out"] != 1 || c.Meta["look_only"] != 2 {
		t.Errorf("recorded %v", c.Meta)
	}
	task, err := f.svc.RunScript.Do(ctx, op, &RunScriptRequest{ScriptRequest: f.named()})
	if err != nil {
		t.Fatal(err)
	}
	all := ended(t, f.db, task.ID)
	if len(all) != before.Hosts || all[agent].Code != bulkCodeLookOnly {
		t.Errorf("on all of them: %+v", all)
	}
}

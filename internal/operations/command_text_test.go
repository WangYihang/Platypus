package operations

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/storage"
)

// hiddenWord is only in the part of a command that the log shortens.
const hiddenWord = "hunter2"

var longArgs = []string{"-c", strings.Repeat("é", 40) + " " + hiddenWord}

const execPlugin = systemPluginPrefix + "process"

func TestCommandInActivityRow(t *testing.T) {
	many := slices.Repeat([]string{"x"}, 18)
	huge := strings.Repeat("é", maxCommandBytes)
	for _, tc := range []struct {
		name, command string
		args          []string
		short, full   string
	}{
		{"short", "ls", []string{"-l", "a b"}, `["-l","a b"]`, ""},
		{"argument", "sh", longArgs, `["-c","` + strings.Repeat("é", 32) + `…"]`, "sh -c '" + longArgs[1] + "'"},
		{"many arguments", "ls", many, `["` + strings.Repeat(`x","`, 16) + `… 2 more"]`, "ls" + strings.Repeat(" x", 18)},
		{"line of a shell", strings.Repeat("a | ", 100), nil, `[]`, strings.Repeat("a | ", 100)},
		{"limit", huge, nil, `[]`, huge[:maxCommandBytes] + fmt.Sprintf("… (%d bytes missing)", maxCommandBytes)},
	} {
		c := &Call{}
		c.setCommand(tc.command, tc.args)
		args, _ := json.Marshal(c.Meta["args"])
		if string(args) != tc.short || c.fullCommand != tc.full {
			t.Errorf("%s: args %s, full command %.80q", tc.name, args, c.fullCommand)
		}
		if s := c.Meta["command"].(string); len(s) > shortTextBytes+len("…") || !utf8.ValidString(s) {
			t.Errorf("%s: command %q", tc.name, s)
		}
	}
	if got := TruncateForAudit("aé", 2); got != "a…" {
		t.Errorf("cut inside of a character: %q", got)
	}
}

// commandReaders are a few callers and whether they see complete commands.
func commandReaders(f *fixture) map[*Caller]bool {
	admin := f.callers["admin"]
	return map[*Caller]bool{
		f.callers["viewer"]: false, f.callers["operator"]: true, admin: true,
		patCaller(admin, authz.ScopesEverywhere, OriginREST, "activity:read", "activity:export", "hosts:read"):                      false,
		patCaller(admin, authz.ScopesEverywhere, OriginREST, "activity:read", "activity:export", "hosts:read", "inventory:history"): true,
	}
}

// Every way to run a command keeps the complete one, and every way to read the
// log shows and finds it for those only who may read command history.
func TestCompleteCommandsNeedHistory(t *testing.T) {
	f := newJobFixture(t)
	ctx := t.Context()
	rows := recordActivities(t, f.db)
	op := *f.callers["operator"]
	op.Origin = OriginREST
	payload, _ := json.Marshal(map[string]any{"command": "sh", "args": longArgs, "cwd": "/srv", "env": map[string]string{"K": hiddenWord}})
	// No agent is connected, so most of these fail; that is recorded, too.
	_, _ = f.svc.Exec.Do(ctx, &op, &ExecRequest{HostTarget: HostTarget{Host: f.dbA.ID}, Command: "sh", Args: longArgs})
	bulk := BulkRequest{Project: "A", Agents: []string{f.dbA.AgentID}}
	_, _ = f.svc.BulkExec.Do(ctx, &op, &BulkExecRequest{BulkRequest: bulk, Command: "sh", Args: longArgs})
	_, _ = f.svc.BulkPluginCall.Do(ctx, &op, &BulkPluginCallRequest{
		Project: "A", Agents: bulk.Agents, PluginID: execPlugin, Method: "exec", Payload: payload,
	})
	_, _ = f.svc.Dispatch.Do(ctx, &op, &DispatchRequest{Project: "A", Command: strings.Repeat("a ", 200) + hiddenWord})
	if _, err := f.svc.CreateResumableSchedule.Do(ctx, &op, &CreateResumableScheduleRequest{
		Project: "A", PluginID: execPlugin, Method: "exec", Request: payload, Every: "daily",
	}); err != nil {
		t.Fatal(err)
	}
	rows("command.exec", 1)
	rows("resumable_schedule.create", 1)
	all, _, err := f.db.Activities().List(ctx, storage.AllHosts(), storage.ActivityFilter{FullCommands: true})
	if err != nil {
		t.Fatal(err)
	}
	total := len(all)
	for _, a := range all {
		if a.FullCommand == "" {
			t.Errorf("%s has no complete command: %s", a.Action, a.Meta)
		}
		if strings.Contains(a.Meta+a.Error, hiddenWord) {
			t.Errorf("%s shows it: %s %s", a.Action, a.Meta, a.Error)
		}
	}
	if total != 5 {
		t.Fatalf("%d rows, want 5", total)
	}

	activity.SetRecorder(nil) // reading adds no rows
	for c, sees := range commandReaders(f.fixture) {
		check := func(path string, got []ActivityView, found, want int) {
			t.Helper()
			text, _ := json.Marshal(got)
			if len(got) != want || strings.Contains(string(text), hiddenWord) != sees || strings.Contains(string(text), `"full_command_hidden":true`) == sees {
				t.Errorf("%s, %s, scopes %v: %d rows, want %d: %s", path, c.Username, c.Scopes, len(got), want, text)
			}
			if (found > 0) != sees {
				t.Errorf("%s, %s, scopes %v: the search finds %d", path, c.Username, c.Scopes, found)
			}
		}
		list := func(q string) ([]ActivityView, int64) {
			page, err := f.svc.ListActivities.Do(ctx, c, &ListActivitiesRequest{Project: "A", IncludeTotal: true, IncludeGlobal: true, Filter: storage.ActivityFilter{Search: q}})
			if err != nil {
				t.Fatal(err)
			}
			return ActivityViews(page.Items), *page.Total
		}
		items, _ := list("")
		_, found := list(hiddenWord)
		check("list", items, int(found), total)

		export := func(q string) []ActivityView {
			e, err := f.svc.ExportActivities.Do(ctx, c, &ExportActivitiesRequest{Project: "A", Format: "csv", Filter: storage.ActivityFilter{Search: q}})
			if err != nil {
				t.Fatal(err)
			}
			page, err := e.Next(ctx)
			if err != nil {
				t.Fatal(err)
			}
			return ActivityViews(page)
		}
		check("export", export(""), len(export(hiddenWord)), total)

		timeline := func(c *Caller, q string) []ActivityView {
			res, err := f.svc.ListHostTimeline.Do(ctx, c, &HostTimelineRequest{HostTarget: HostTarget{Host: f.dbA.ID}, Sources: []string{storage.TimelinePlatypus}, Query: q})
			if err != nil {
				t.Fatal(err)
			}
			var out []ActivityView
			for _, r := range res.Events {
				out = append(out, *r.Activity)
			}
			return out
		}
		rest := *c
		rest.Origin = OriginREST
		check("timeline", timeline(&rest, ""), len(timeline(&rest, hiddenWord)), 1)
		ai := *c
		ai.Origin = OriginMCP
		if got := timeline(&ai, ""); len(got) != 1 || got[0].FullCommand != "" || got[0].Meta != nil {
			t.Errorf("an AI tool gets the details: %+v", got)
		}
		if got := timeline(&ai, hiddenWord); (len(got) == 1) != sees {
			t.Errorf("an AI tool of %s finds %d", c.Username, len(got))
		}
	}

	// The log of the server: a global admin, and a token of theirs.
	global := f.callers["global-admin"]
	for c, sees := range map[*Caller]bool{global: true, patCaller(global, authz.ScopesEverywhere, OriginREST, "activity:read", "activity:export"): false} {
		filter := storage.ActivityFilter{Search: hiddenWord}
		page, err := f.svc.ListAllActivities.Do(ctx, c, &ListAllActivitiesRequest{Filter: filter})
		if err != nil || (len(page.Items) > 0) != sees {
			t.Errorf("server log, scopes %v: %v, %v", c.Scopes, page, err)
		}
		e, err := f.svc.ExportAllActivities.Do(ctx, c, &ExportAllActivitiesRequest{Format: "jsonl", Filter: filter})
		if err != nil {
			t.Fatal(err)
		}
		if items, err := e.Next(ctx); err != nil || slices.ContainsFunc(items, func(a *storage.Activity) bool { return a.FullCommand != "" }) != sees {
			t.Errorf("server export, scopes %v: %v, %v", c.Scopes, items, err)
		}
	}
}

// Jobs and schedules keep the request of their plugin call, which can be a command.
func TestJobRequestsShortenCommands(t *testing.T) {
	f := newJobFixture(t)
	ctx := t.Context()
	now := time.Now().UnixMilli()
	request, _ := json.Marshal(map[string]any{"command": "sh", "args": longArgs, "env": map[string]string{"K": hiddenWord}})
	if err := f.db.ResumableJobs().Create(ctx, &storage.ResumableJob{
		ID: "exec", ProjectID: "A", HostID: f.dbA.ID, AgentID: f.dbA.AgentID, PluginID: execPlugin, Method: "exec",
		RequestJSON: string(request), State: storage.ResumableStateRunning, CreatedAt: now, UpdatedAt: now, NextRunAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.ResumableJobs().CreateSchedule(ctx, &storage.ResumableJobSchedule{
		ID: "exec", ProjectID: "A", PluginID: execPlugin, Method: "exec", RequestJSON: string(request), Every: "daily", CreatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	for c, sees := range commandReaders(f.fixture) {
		jobs, err := f.svc.ListResumableJobs.Do(ctx, c, &ListResumableJobsRequest{Project: "A"})
		if err != nil {
			t.Fatal(err)
		}
		job, err := f.svc.GetResumableJob.Do(ctx, c, &ResumableJobRequest{Project: "A", JobID: "exec"})
		if err != nil {
			t.Fatal(err)
		}
		schedules, err := f.svc.ListResumableSchedules.Do(ctx, c, &ListResumableSchedulesRequest{Project: "A"})
		if err != nil {
			t.Fatal(err)
		}
		requests := map[string]string{"job": job.Job.RequestJSON}
		for _, j := range jobs.Jobs {
			requests["job "+j.ID] = j.RequestJSON
		}
		for _, s := range schedules.Schedules {
			requests["schedule "+s.ID] = s.RequestJSON
		}
		for what, got := range requests {
			isCommand := what == "job" || strings.HasSuffix(what, " exec")
			if strings.Contains(got, hiddenWord) != (sees && isCommand) || isCommand && !strings.Contains(got, `"command":"sh"`) {
				t.Errorf("%s as %s, scopes %v: %s", what, c.Username, c.Scopes, got)
			}
		}
	}
}

// The error of an agent repeats the command it could not start.
func TestErrorsShowNoMoreOfACommand(t *testing.T) {
	command := strings.Repeat("a", 300) + hiddenWord
	c := &Call{Spec: &Spec{Audit: &AuditSpec{}}, Caller: &Caller{Origin: OriginREST}}
	c.setCommand(command, nil)
	c.setMeta("agent_err", "fork/exec "+command)
	in := auditRow(c, fmt.Errorf("fork/exec %s", command))
	if strings.Contains(in.Error+fmt.Sprint(in.Meta), hiddenWord) || !strings.Contains(in.FullCommand, hiddenWord) {
		t.Errorf("%+v", in)
	}
}

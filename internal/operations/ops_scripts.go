package operations

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/cryptobox"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/readyscripts"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Saved scripts. Whoever may run commands on the project's hosts may read,
// save, run and delete them. A run is a bulk task of the kind exec;
// ScriptSchedules begins those that are due.

const (
	// MaxScripts is how many a project may have.
	MaxScripts = 200
	// maxPowerShellChars fits the command line of Windows once it is encoded.
	maxPowerShellChars      = 12_000
	defaultScriptTimeoutSec = 5 * 60
	// maxScriptTimeoutSec is the longest an agent runs a command.
	maxScriptTimeoutSec = 60 * 60
)

// ListScriptsRequest lists a project's scripts, the oldest first.
type ListScriptsRequest struct {
	Project string
	ListPage
}

func (r *ListScriptsRequest) scope() Scope { return Scope{Project: r.Project} }

// ScriptRequest names a script of a project.
type ScriptRequest struct {
	Project string
	ID      string
}

func (r *ScriptRequest) scope() Scope {
	return Scope{Project: r.Project, Object: &ObjectRef{Kind: ObjectScript, ID: r.ID}}
}

// ScriptView is a script as the API shows it. Times are Unix milliseconds,
// absent when unset.
type ScriptView struct {
	ID        string `json:"id"`
	ProjectID string `json:"project_id"`
	Name      string `json:"name"`
	// Text is on a single script only.
	Text string `json:"text,omitempty"`
	// Unreadable: the server's key has changed and cannot open the text.
	Unreadable  bool               `json:"unreadable,omitempty"`
	Interpreter string             `json:"interpreter" enums:"sh,bash,python3,powershell"`
	TimeoutSec  int64              `json:"timeout_sec"`
	Scope       storage.AlertScope `json:"scope"`
	// Schedule is absent when it runs only by hand. It runs with the right of
	// who saved the script last.
	Schedule    *storage.Schedule `json:"schedule,omitempty"`
	NextRunAtMs int64             `json:"next_run_at_ms,omitempty"`
	// NewHosts: it also runs once on each host that is approved from now on,
	// with the same right.
	NewHosts bool `json:"new_hosts,omitempty"`
	// StoppedAtMs is when it stopped to run by itself, because who saved
	// the script last may no longer run commands. Saving it starts it again.
	StoppedAtMs int64 `json:"stopped_at_ms,omitempty"`
	// Skipped is why the latest run, due at SkippedAtMs, was left out:
	// overlap (the one before had unfinished hosts), late (the server was
	// down), no_hosts or error. Absent when it was not.
	Skipped     string `json:"skipped,omitempty" enums:"overlap,late,no_hosts,error"`
	SkippedAtMs int64  `json:"skipped_at_ms,omitempty"`
	// Revision goes up with every save; a change names the one it is made on.
	Revision      int64  `json:"revision"`
	CreatedAtMs   int64  `json:"created_at_ms"`
	UpdatedAtMs   int64  `json:"updated_at_ms"`
	UpdatedBy     string `json:"updated_by"`
	UpdatedByName string `json:"updated_by_name,omitempty"`
	// LastRun is absent before the first.
	LastRun *BulkTaskView `json:"last_run,omitempty"`
}

// ScriptsPage is one page of scripts.
type ScriptsPage struct {
	Scripts    []ScriptView `json:"scripts"`
	NextCursor string       `json:"next_cursor,omitempty"`
}

// ScriptFields are what a user chooses of a script. In a change, absent
// fields stay; Scope and Schedule are replaced as a whole.
type ScriptFields struct {
	Name *string `json:"name,omitempty"`
	// Text is at most 64 KiB, for powershell 12000 characters.
	Text *string `json:"text,omitempty"`
	// Interpreter runs it: sh, bash and python3 on all but Windows,
	// powershell on Windows. Default: bash.
	Interpreter *string `json:"interpreter,omitempty" enums:"sh,bash,python3,powershell"`
	// TimeoutSec is for each host. Default: 300, at most 3600.
	TimeoutSec *int64              `json:"timeout_sec,omitempty"`
	Scope      *storage.AlertScope `json:"scope,omitempty"`
	// Schedule is {} to run it only by hand.
	Schedule *storage.Schedule `json:"schedule,omitempty"`
	// NewHosts runs it once on each host in scope that is approved after it was
	// turned on, when the host is online.
	NewHosts *bool `json:"new_hosts,omitempty"`
}

// CreateScriptRequest adds a script.
type CreateScriptRequest struct {
	Project string
	ScriptFields
}

func (r *CreateScriptRequest) scope() Scope { return Scope{Project: r.Project} }

// UpdateScriptRequest changes one, as it was at Revision.
type UpdateScriptRequest struct {
	ScriptRequest
	Revision int64
	ScriptFields
}

// RunScriptRequest runs a script now.
type RunScriptRequest struct {
	ScriptRequest
	// Agents are the hosts to run it on; without them it runs on its own.
	Agents []string
	// Revision, unless it is 0, is the only one to run.
	Revision int64

	scheduled, newHosts bool
}

// ScriptHostsRequest asks where a script of these fields would run.
type ScriptHostsRequest struct {
	Project     string
	Scope       storage.AlertScope
	Interpreter string
}

func (r *ScriptHostsRequest) scope() Scope { return Scope{Project: r.Project} }

// ScriptHosts are the hosts in scope now, and those that a run leaves out.
type ScriptHosts struct {
	Hosts int `json:"hosts"`
	// LeftOut have another system than the interpreter is for.
	LeftOut int `json:"left_out"`
	// LookOnly have the system, but are set to look only.
	LookOnly int `json:"look_only"`
}

// ReadyScriptsRequest asks for the scripts that come with the server.
type ReadyScriptsRequest struct{ Project string }

func (r *ReadyScriptsRequest) scope() Scope { return Scope{Project: r.Project} }

// ReadyScripts are the scripts that come with the server.
type ReadyScripts struct {
	Scripts []readyscripts.ReadyScript `json:"scripts"`
}

// DeletedScript is the answer to deleting one.
type DeletedScript struct {
	Deleted bool `json:"deleted"`
}

func (s *Service) registerScripts() {
	audit := func(action string, reads bool) *AuditSpec {
		return &AuditSpec{Category: storage.CategoryCommand, Action: action, Reads: reads}
	}
	s.ListScripts = define(s, Spec{Name: "script_list", Action: authz.HostsExec, Reach: ReachFiltered, HostUser: HostUserNoHost, Audit: audit("script.list", true)}, s.listScripts)
	s.GetScript = define(s, Spec{Name: "script_get", Action: authz.HostsExec, Reach: ReachFiltered, HostUser: HostUserNoHost, Audit: audit("script.get", true)}, s.getScript)
	s.ReadyScripts = define(s, Spec{Name: "ready_script_list", Action: authz.HostsExec, Reach: ReachNoHosts, HostUser: HostUserNoHost}, s.readyScripts)
	s.ScriptHosts = define(s, Spec{Name: "script_hosts", Action: authz.HostsExec, Reach: ReachFiltered, HostUser: HostUserNoHost}, s.scriptHosts)
	s.CreateScript = define(s, Spec{
		Name: "script_create", Action: authz.HostsExec, Reach: ReachRefused, SideEffect: Additive, Audit: audit("script.create", false),
	}, s.createScript)
	s.UpdateScript = define(s, Spec{
		Name: "script_update", Action: authz.HostsExec, Reach: ReachRefused, SideEffect: Destructive, Audit: audit("script.update", false),
	}, s.updateScript)
	s.DeleteScript = define(s, Spec{
		Name: "script_delete", Action: authz.HostsExec, Reach: ReachRefused, SideEffect: Destructive, Audit: audit("script.delete", false),
	}, s.deleteScript)
	s.RunScript = define(s, Spec{
		Name: "script_run", Action: authz.HostsExec, Reach: ReachFiltered, HostUser: HostUserRuns, SideEffect: Destructive, RateLimited: true, Audit: audit("script.run", false),
	}, s.runScript)
}

// runsOn: the interpreter is for the system os.
func runsOn(interpreter, os string) bool {
	return (interpreter == interpreterPowerShell) == (os == "windows")
}

// lookOnly: the host is set to look only, and would refuse the script (#710).
func lookOnly(agent *plugincompat.Advertisement) bool {
	return plugincompat.Resolve(agent).HasFeature(plugincompat.FeatureLookOnly)
}

func checkInterpreter(name string) error {
	if interpreters[name] == nil {
		return Errorf(apierror.CodeInvalidArgument, "interpreter must be sh, bash, python3 or powershell")
	}
	return nil
}

// apply checks the fields and sets them on v.
func (f *ScriptFields) apply(v *storage.Script, now time.Time) error {
	if f.Name != nil {
		name, err := checkName(*f.Name)
		if err != nil {
			return err
		}
		v.Name = name
	}
	if f.Interpreter != nil {
		v.Interpreter = *f.Interpreter
	}
	if f.TimeoutSec != nil {
		v.TimeoutSec = *f.TimeoutSec
	}
	if f.Text != nil {
		v.Text, v.Unreadable = *f.Text, false
	}
	if f.Scope != nil {
		scope, err := checkAlertScope(*f.Scope)
		if err != nil {
			return err
		}
		v.Scope = scope
	}
	wanted := v.Schedule
	if f.Schedule != nil {
		wanted = *f.Schedule
	}
	if f.NewHosts != nil {
		v.NewHosts = *f.NewHosts
	}
	// Also when it stays: one that had stopped starts again.
	var err error
	if v.Schedule, v.NextRunAt, err = nextRun(wanted, now); err != nil {
		return err
	}
	return checkScript(v)
}

func checkScript(v *storage.Script) error {
	if err := checkInterpreter(v.Interpreter); err != nil {
		return err
	}
	if v.TimeoutSec < 1 || v.TimeoutSec > maxScriptTimeoutSec {
		return Errorf(apierror.CodeInvalidArgument, "timeout_sec must be 1 to %d", maxScriptTimeoutSec)
	}
	if v.Interpreter != interpreterPowerShell {
		v.Text = strings.ReplaceAll(v.Text, "\r\n", "\n")
	}
	switch {
	case v.Unreadable:
		return Errorf(apierror.CodeConflict, "the stored text cannot be read with this server's key; save the script with its text")
	case strings.TrimSpace(v.Text) == "":
		return Errorf(apierror.CodeInvalidArgument, "text is required")
	case strings.ContainsRune(v.Text, 0):
		return Errorf(apierror.CodeInvalidArgument, "text must not contain NUL characters")
	case len(v.Text) > maxCommandBytes:
		return Errorf(apierror.CodeInvalidArgument, "text must be at most %d bytes", maxCommandBytes)
	case v.Interpreter == interpreterPowerShell && len(utf16.Encode([]rune(v.Text))) > maxPowerShellChars:
		return Errorf(apierror.CodeInvalidArgument, "text for powershell must be at most %d characters", maxPowerShellChars)
	}
	return nil
}

// describeScript has the activity row tell what v is, with its full text.
func (c *Call) describeScript(v *storage.Script) {
	c.setTarget("script", v.ID, v.Name)
	c.setCommand(v.Text, nil)
	c.setMeta("interpreter", v.Interpreter)
	c.setMeta("timeout_ms", v.TimeoutSec*1000)
}

// saved is by whom c saves v, which its schedule then runs as.
func (c *Call) saved(v *storage.Script) {
	v.UpdatedBy, v.TokenID = c.Caller.UserID, ""
	if c.Caller.Token {
		v.TokenID = c.Caller.TokenID
	}
	c.setMeta("scope", v.Scope)
	if v.Schedule.Every != "" {
		c.setMeta("schedule", v.Schedule)
	}
	if v.NewHosts {
		c.setMeta("new_hosts", true)
	}
}

func (s *Service) createScript(ctx context.Context, c *Call, req *CreateScriptRequest) (*ScriptView, error) {
	if req.Name == nil || req.Text == nil {
		return nil, Errorf(apierror.CodeInvalidArgument, "name and text are required")
	}
	v := &storage.Script{ProjectID: c.Resource.ProjectID, Interpreter: interpreterBash, TimeoutSec: defaultScriptTimeoutSec}
	if err := req.apply(v, s.now()); err != nil {
		return nil, err
	}
	c.saved(v)
	c.describeScript(v)
	err := s.db.Scripts().Create(ctx, v, MaxScripts, s.now())
	if errors.Is(err, storage.ErrTooManyScripts) {
		return nil, Errorf(apierror.CodeConflict, "the project has %d scripts, which is the most it may have: delete one first", MaxScripts)
	}
	if err != nil {
		return nil, saveScriptError(err)
	}
	c.describeScript(v) // now with its id
	return s.scriptView(ctx, v, map[string]string{}), nil
}

func saveScriptError(err error) error {
	if errors.Is(err, cryptobox.ErrKEKMissing) {
		return &Error{Kind: apierror.CodeNotConfigured, Msg: "scripts are stored encrypted; set " + cryptobox.EnvVar, Err: err}
	}
	return &Error{Kind: apierror.CodeInternal, Msg: "save script", Err: err}
}

func (s *Service) updateScript(ctx context.Context, c *Call, req *UpdateScriptRequest) (*ScriptView, error) {
	v := c.Object.(*storage.Script)
	c.setTarget("script", v.ID, v.Name)
	changed := Errorf(apierror.CodeConflict, "the script was changed meanwhile; load it again")
	if req.Revision != v.Revision {
		return nil, changed
	}
	if err := req.apply(v, s.now()); err != nil {
		return nil, err
	}
	c.saved(v)
	c.describeScript(v)
	err := s.db.Scripts().Update(ctx, v, s.now())
	if errors.Is(err, storage.ErrScriptChanged) {
		return nil, changed
	}
	if err != nil {
		return nil, saveScriptError(err)
	}
	return s.getScript(ctx, c, &req.ScriptRequest)
}

func (s *Service) deleteScript(ctx context.Context, c *Call, _ *ScriptRequest) (*DeletedScript, error) {
	v := c.Object.(*storage.Script)
	c.describeScript(v)
	if err := s.db.Scripts().Delete(ctx, v.ID); err != nil {
		return nil, lookupError(err, ObjectScript, "delete script")
	}
	return &DeletedScript{Deleted: true}, nil
}

func (s *Service) scriptView(ctx context.Context, v *storage.Script, names map[string]string) *ScriptView {
	out := &ScriptView{
		ID: v.ID, ProjectID: v.ProjectID, Name: v.Name, Text: v.Text, Unreadable: v.Unreadable, Interpreter: v.Interpreter, TimeoutSec: v.TimeoutSec,
		Scope: v.Scope, NextRunAtMs: v.NextRunAt, NewHosts: v.NewHosts, StoppedAtMs: v.StoppedAt, Skipped: v.Skipped, SkippedAtMs: v.SkippedAt, Revision: v.Revision,
		CreatedAtMs: v.CreatedAt, UpdatedAtMs: v.UpdatedAt, UpdatedBy: v.UpdatedBy, UpdatedByName: s.username(ctx, v.UpdatedBy, names),
	}
	if v.Schedule.Every != "" {
		out.Schedule = &v.Schedule
	}
	return out
}

func (s *Service) scriptViews(ctx context.Context, reach storage.HostReach, rows []*storage.Script) ([]ScriptView, error) {
	last, err := s.db.BulkTasks().LatestOfScripts(ctx, reach, distinct(rows, func(v *storage.Script) string { return v.ID }))
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list the latest runs", Err: err}
	}
	names := map[string]string{}
	out := make([]ScriptView, len(rows))
	for i, v := range rows {
		out[i] = *s.scriptView(ctx, v, names)
		if t := last[v.ID]; t != nil {
			run := s.bulkTaskView(ctx, t, names)
			out[i].LastRun = &run
		}
	}
	return out, nil
}

func (s *Service) listScripts(ctx context.Context, c *Call, req *ListScriptsRequest) (*ScriptsPage, error) {
	reach := c.visible()
	page, err := req.page()
	if err != nil {
		return nil, err
	}
	rows, next, err := s.db.Scripts().List(ctx, c.Resource.ProjectID, page)
	if err != nil {
		return nil, listError("list scripts", err)
	}
	views, err := s.scriptViews(ctx, reach, rows)
	if err != nil {
		return nil, err
	}
	for i := range views {
		views[i].Text = ""
	}
	return &ScriptsPage{Scripts: views, NextCursor: next}, nil
}

func (s *Service) getScript(ctx context.Context, c *Call, req *ScriptRequest) (*ScriptView, error) {
	v, err := s.db.Scripts().Get(ctx, req.ID)
	if err != nil {
		return nil, lookupError(err, ObjectScript, "read script")
	}
	c.setTarget("script", v.ID, v.Name)
	views, err := s.scriptViews(ctx, c.visible(), []*storage.Script{v})
	if err != nil {
		return nil, err
	}
	return &views[0], nil
}

// scriptTargets are the hosts of the project in reach that a script is for, in scope
// or with agents exactly those, and how many it leaves out. The look-only ones
// are among them with their outcome, as nothing runs there.
func (s *Service) scriptTargets(ctx context.Context, reach storage.HostReach, project, interpreter string, scope storage.AlertScope, agents []string) (on []*storage.BulkTaskHost, count ScriptHosts, err error) {
	hosts, err := s.db.Scripts().Hosts(ctx, reach, project, scope, agents)
	if err != nil {
		return nil, count, &Error{Kind: apierror.CodeInternal, Msg: "list hosts", Err: err}
	}
	if missing := countDistinct(agents) - len(hosts); agents != nil && missing > 0 {
		return nil, count, Errorf(apierror.CodeInvalidArgument, "%d of the agents are not approved hosts of this project", missing)
	}
	for _, h := range hosts {
		switch {
		case !runsOn(interpreter, h.OS):
			count.LeftOut++
		case lookOnly(h.AgentSupport):
			count.LookOnly++
			on = append(on, &storage.BulkTaskHost{
				HostID: h.ID, AgentID: h.AgentID, Hostname: h.Name, State: storage.BulkCancelled, Code: bulkCodeLookOnly, Error: whyLookOnly,
			})
		default:
			on = append(on, &storage.BulkTaskHost{HostID: h.ID, AgentID: h.AgentID, Hostname: h.Name})
		}
	}
	count.Hosts = len(on) - count.LookOnly
	return on, count, nil
}

func (s *Service) scriptHosts(ctx context.Context, c *Call, req *ScriptHostsRequest) (*ScriptHosts, error) {
	reach := c.visible()
	if err := checkInterpreter(req.Interpreter); err != nil {
		return nil, err
	}
	scope, err := checkAlertScope(req.Scope)
	if err != nil {
		return nil, err
	}
	_, count, err := s.scriptTargets(ctx, reach, c.Resource.ProjectID, req.Interpreter, scope, nil)
	return &count, err
}

func (s *Service) readyScripts(context.Context, *Call, *ReadyScriptsRequest) (*ReadyScripts, error) {
	return &ReadyScripts{Scripts: readyscripts.All}, nil
}

// errNoScriptHosts: there is no host to run a script on.
var errNoScriptHosts = errors.New("no hosts")

func (s *Service) runScript(ctx context.Context, c *Call, req *RunScriptRequest) (*BulkTaskView, error) {
	v, reach := c.Object.(*storage.Script), c.visible()
	c.describeScript(v)
	if req.Revision != 0 && req.Revision != v.Revision {
		return nil, Errorf(apierror.CodeConflict, "the script was changed meanwhile; load it again")
	}
	if err := checkScript(v); err != nil {
		return nil, err
	}
	if req.Agents != nil && len(req.Agents) == 0 {
		return nil, Errorf(apierror.CodeInvalidArgument, "agent_ids is empty; leave it out for the hosts of the script")
	}
	if n := countDistinct(req.Agents); n > MaxBulkAgents {
		return nil, tooManyAgents(n)
	}
	if s.links == nil || s.bulk == nil {
		return nil, Errorf(apierror.CodeNotConfigured, "agent links not configured")
	}
	hosts, count, err := s.scriptTargets(ctx, reach, v.ProjectID, v.Interpreter, v.Scope, req.Agents)
	if err != nil {
		return nil, err
	}
	c.describeRun(req, count)
	if len(hosts) == 0 {
		return nil, &Error{Kind: apierror.CodeConflict, Msg: "there is no host to run the script on", Err: errNoScriptHosts}
	}
	request, err := json.Marshal(execTask{Command: v.Text, Interpreter: v.Interpreter, TimeoutMs: uint32(v.TimeoutSec) * 1000}) //nolint:gosec // G115: checkScript bounds it
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "store task", Err: err}
	}
	selector := ""
	if req.Agents == nil {
		selector = scopeSelector(v.Scope)
	}
	t, err := s.createBulkTask(ctx, c, &BulkRequest{Selector: selector}, &storage.BulkTask{
		Kind: bulkKindExec, Title: v.Name, Request: string(request), ScriptID: v.ID, Scheduled: req.scheduled, NewHosts: req.newHosts,
	}, "", hosts)
	if err != nil {
		return nil, err
	}
	view := s.bulkTaskView(ctx, t, map[string]string{})
	s.bulk.start(ctx, t.ID, nil)
	return &view, nil
}

func (c *Call) describeRun(req *RunScriptRequest, count ScriptHosts) {
	c.setMeta("agents", count.Hosts)
	if req.newHosts {
		c.setMeta("new_hosts", true)
	}
	if count.LeftOut > 0 {
		c.setMeta("left_out", count.LeftOut)
	}
	if count.LookOnly > 0 {
		c.setMeta("look_only", count.LookOnly)
	}
}

// scopeSelector is how a task's hosts were chosen, as a person reads it.
func scopeSelector(scope storage.AlertScope) string {
	var parts []string
	if scope.Tag != "" {
		parts = append(parts, "tag:"+scope.Tag)
	}
	if scope.NotTag != "" {
		parts = append(parts, "not tag:"+scope.NotTag)
	}
	return strings.Join(parts, ", ")
}

// again is a run of the same script that repeats the text that ran, not the one the script has now.
func (t *execTask) again(run *storage.BulkTask) scriptRun {
	if t.Interpreter == "" {
		return scriptRun{}
	}
	return scriptRun{id: run.ScriptID, title: run.Title, interpreter: t.Interpreter, newHosts: run.NewHosts}
}

// scriptRun makes a bulk command the run of a script.
type scriptRun struct {
	id, title, interpreter string
	newHosts               bool
}

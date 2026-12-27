package operations

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Reading, cancelling and retrying stored bulk tasks. The
// permission is that of what a task does (Scope.BulkTask), not of who
// started it. None of these is a tool for AI agents: their output comes
// from many hosts at once.

// ListBulkTasksRequest lists a project's bulk tasks, newest first.
type ListBulkTasksRequest struct {
	Project string
	// Kind lists these kinds only, separated by commas.
	Kind string
	// Active, a boolean as the query string gives it, lists unfinished
	// tasks only.
	Active string
	// Script lists the runs of this script only, Host the tasks of this host.
	Script, Host string
	ListPage
}

func (r *ListBulkTasksRequest) scope() Scope { return Scope{Project: r.Project} }

// BulkTaskView is a bulk task as the API shows it. Times are Unix
// milliseconds, 0 when unset.
type BulkTaskView struct {
	ID        string `json:"id"`
	ProjectID string `json:"project_id"`
	Kind      string `json:"kind" enums:"exec,connect_check,agent_upgrade,plugin_install,plugin_upgrade,package_check,package_install,ssh_key_add,ssh_key_remove,ssh_key_restore,file_send,file_restore,file_delete,file_trash,host_report"`
	// Title says in one line what the task does.
	Title string `json:"title"`
	// State is running until every host has an outcome, then finished.
	State string `json:"state" enums:"running,finished"`
	// Hosts is the number of hosts, Counts how many are in each state.
	Hosts int `json:"hosts"`
	// Hosts per state.
	Counts map[string]int `json:"counts"`
	// Codes is how many hosts have each code (BulkTaskHostView.code),
	// such as needs_approval; absent when none has one.
	Codes          map[string]int `json:"codes,omitempty"`
	Selector       string         `json:"selector,omitempty"`
	MaxConcurrency int            `json:"max_concurrency"`
	// StopAfter: once that many hosts failed or are unknown, the queued ones
	// are cancelled with the code stopped. Absent: never.
	StopAfter int `json:"stop_after,omitempty"`
	// ScriptID is the script it runs, Scheduled whether its schedule began it.
	ScriptID  string `json:"script_id,omitempty"`
	Scheduled bool   `json:"scheduled,omitempty"`
	// NewHosts: it runs the script on hosts because they are new.
	NewHosts bool `json:"new_hosts,omitempty"`
	// RetryOf is the task this one repeats for some of its hosts.
	RetryOf       string `json:"retry_of,omitempty"`
	CreatedBy     string `json:"created_by"`
	CreatedByName string `json:"created_by_name,omitempty"`
	// HostUser is the user of the hosts that it runs as, because of the role of
	// who started it; absent for that of the agent.
	HostUser      string `json:"host_user,omitempty"`
	CreatedAtMs   int64  `json:"created_at_ms"`
	CancelledAtMs int64  `json:"cancelled_at_ms,omitempty"`
	CancelledBy   string `json:"cancelled_by,omitempty"`
	FinishedAtMs  int64  `json:"finished_at_ms,omitempty"`
	// FileUntilMs is until when the file of a finished task that sent one can
	// be sent again; then the server deletes it.
	FileUntilMs int64 `json:"file_until_ms,omitempty"`
	// Request is what was asked for, on a single task only. For a
	// command: command, args, cwd, timeout_ms, interpreter (of a script,
	// whose text is the command) and env_names (the names
	// of its environment variables; their values are not kept). For a
	// connection check: address, port and tls. For an
	// agent upgrade: target_version and channel. For a plugin install or
	// upgrade: plugin_id, version, source, publisher_key_id, wasm_sha256,
	// granted_capabilities (for an upgrade: beyond each host's own),
	// confirm_scope_change and scope_digest. For package updates:
	// security_only, and for an install check_id and restart. For SSH keys:
	// fingerprints and names (their comments), to add them user and keys, to
	// remove them last_way_in, to restore files of (a task) and of_kind. For a
	// file: name, path, size, sha256, owner and mode, and to restore of. To
	// delete files or move them to the trash: paths and recursive. For a
	// host report, which has the id of its task: sections, commands and values.
	Request json.RawMessage `json:"request,omitempty" swaggertype:"object"`
}

// Task states (BulkTaskView.State).
const (
	bulkTaskRunning  = "running"
	bulkTaskFinished = "finished"
)

// BulkTasksPage is one page of bulk tasks.
type BulkTasksPage struct {
	Tasks      []BulkTaskView
	NextCursor string
}

// BulkTaskRequest names a bulk task of a project.
type BulkTaskRequest struct {
	Project string
	ID      string
}

func (r *BulkTaskRequest) scope() Scope { return Scope{Project: r.Project, BulkTask: r.ID} }

// ListBulkTaskHostsRequest lists a bulk task's hosts in request order.
type ListBulkTaskHostsRequest struct {
	BulkTaskRequest
	// State and Code limit the list to these states or codes, separated
	// by commas. A state may be narrowed by a code: failed:busy, or
	// failed:!busy for every other code.
	State string
	Code  string
	ListPage
}

// BulkTaskHostRequest names one host of a bulk task by its position.
type BulkTaskHostRequest struct {
	BulkTaskRequest
	Seq string
}

// BulkTaskHostView is one host of a bulk task.
type BulkTaskHostView struct {
	// Its place in the task.
	Seq      int    `json:"seq"`
	HostID   string `json:"host_id"`
	AgentID  string `json:"agent_id"`
	Hostname string `json:"hostname"`
	State    string `json:"state" enums:"queued,running,succeeded,failed,offline,cancelled,unknown"`
	// Code refines state for programs, such as exit_nonzero, not_sent,
	// no_reply, server_stopped, forbidden, host_archived, those of a
	// connection check, busy (another
	// batch is upgrading the agent), needs_approval, incompatible or
	// up_to_date.
	Code         string `json:"code,omitempty"`
	Error        string `json:"error,omitempty"`
	StartedAtMs  int64  `json:"started_at_ms,omitempty"`
	FinishedAtMs int64  `json:"finished_at_ms,omitempty"`
	// Reply is the answer of a host that ran a command, on a single
	// host only.
	Reply *BulkReply `json:"-"`
	// ExitCode and Output are those of a host that ran a command: its exit
	// code and the start of what it printed, for a list. A command that
	// failed shows its stderr, if it wrote any.
	ExitCode *int32 `json:"exit_code,omitempty"`
	Output   string `json:"output,omitempty"`
	// Connection is what a connection check found.
	Connection *ConnectionCheck `json:"connection,omitempty"`
	// Upgrade is how far the host's agent upgrade got, or how it ended;
	// absent before the agent said anything.
	Upgrade *UpgradeOutcome `json:"upgrade,omitempty"`
	// Plugin is what a plugin install or upgrade came to on the host:
	// the row of the bulk plugin routes, with the scope change to approve
	// (needs_approval) or what the agent lacks (incompatible). Absent
	// before, and for a host the task did not get to.
	Plugin *BulkInstallReply `json:"plugin,omitempty"`
	// Packages is what a check for package updates found on the host, or an
	// install did. The packages themselves and the log are on a single host only.
	Packages *PackageUpdates `json:"packages,omitempty"`
	// SSHKeys is what an SSH key task changed on the host.
	SSHKeys *SSHKeyChanges `json:"ssh_keys,omitempty"`
	// File is what sending or restoring a file did on the host.
	File *FileChange `json:"file,omitempty"`
	// Removed is how far deleting files, or moving them to the trash, got. The
	// failures are on a single host only.
	Removed *PathsRemoved `json:"removed,omitempty"`
}

// BulkTaskHostsPage is one page of a bulk task's hosts.
type BulkTaskHostsPage struct {
	Hosts      []BulkTaskHostView
	NextCursor string
}

// RetryBulkTaskRequest repeats a finished task on the hosts whose state
// is one of States (failed and offline when empty; each may be narrowed
// by a code, as in a list) and, when Codes are given, whose code is one
// of them.
type RetryBulkTaskRequest struct {
	BulkTaskRequest
	States []string
	Codes  []string
	// ScopeApproval, for a plugin task, approves the scope change with
	// Digest, and repeats only the hosts that wait for that approval.
	ScopeApproval
}

func (s *Service) registerBulkTasks() {
	audit := func(action string) *AuditSpec {
		return &AuditSpec{Category: storage.CategoryCommand, Action: action, Target: TargetProject}
	}
	s.ListBulkTasks = define(s, Spec{Name: "bulk_task_list", Action: authz.HostsRead, Reach: ReachFiltered}, s.listBulkTasks)
	// The interceptor asks for the permission of the task's kind.
	s.GetBulkTask = define(s, Spec{Name: "bulk_task_get", Action: authz.HostsRead, Reach: ReachFiltered, HostUser: HostUserNoHost}, s.getBulkTask)
	s.ListBulkTaskHosts = define(s, Spec{Name: "bulk_task_hosts", Action: authz.HostsRead, Reach: ReachFiltered, HostUser: HostUserNoHost}, s.listBulkTaskHosts)
	s.GetBulkTaskHost = define(s, Spec{Name: "bulk_task_host", Action: authz.HostsRead, Reach: ReachFiltered, HostUser: HostUserNoHost}, s.getBulkTaskHost)
	s.CancelBulkTask = define(s, Spec{
		Name: "bulk_task_cancel", Action: authz.HostsRead, Reach: ReachFiltered, HostUser: HostUserNoHost, SideEffect: Additive, Audit: audit("bulk_task.cancel"),
	}, s.cancelBulkTask)
	// The new task draws on the rate limit through its own operation, which also
	// decides about a user of the hosts.
	s.RetryBulkTask = define(s, Spec{
		Name: "bulk_task_retry", Action: authz.HostsRead, Reach: ReachFiltered, HostUser: HostUserNoHost, SideEffect: Destructive, Audit: audit("bulk_task.retry"),
	}, s.retryBulkTask)
}

func (s *Service) listBulkTasks(ctx context.Context, c *Call, req *ListBulkTasksRequest) (*BulkTasksPage, error) {
	reach := c.visible()
	page, err := req.page()
	if err != nil {
		return nil, err
	}
	f := storage.BulkTaskFilter{ProjectID: c.Resource.ProjectID, ScriptID: req.Script, HostID: req.Host, PageOpts: page}
	if req.Active != "" {
		if f.Active, err = strconv.ParseBool(req.Active); err != nil {
			return nil, Errorf(apierror.CodeInvalidArgument, "active must be true or false")
		}
	}
	var only []string
	if req.Kind != "" {
		only = strings.Split(req.Kind, ",")
	}
	for _, kind := range only {
		if _, ok := s.bulk.kinds[kind]; !ok {
			return nil, Errorf(apierror.CodeInvalidArgument, "unknown kind %q", kind)
		}
	}
	if f.Kinds, err = s.visibleBulkKinds(ctx, c, only); err != nil {
		return nil, err
	}
	tasks, next, err := s.db.BulkTasks().List(ctx, reach, f)
	if err != nil {
		return nil, listError("list bulk tasks", err)
	}
	out := &BulkTasksPage{Tasks: make([]BulkTaskView, len(tasks)), NextCursor: next}
	names := map[string]string{}
	for i, t := range tasks {
		out.Tasks[i] = s.bulkTaskView(ctx, t, names)
	}
	return out, nil
}

// visibleBulkKinds lists the kinds (of only, when set) whose tasks the
// caller may see in the call's project.
func (s *Service) visibleBulkKinds(ctx context.Context, c *Call, only []string) ([]string, error) {
	var kinds []string
	for name, kind := range s.bulk.kinds {
		if len(only) > 0 && !slices.Contains(only, name) {
			continue
		}
		ok, err := s.allowed(ctx, c, kind.action)
		if err != nil {
			return nil, err
		}
		if ok {
			kinds = append(kinds, name)
		}
	}
	return kinds, nil
}

// bulkTaskView projects t. names caches usernames by id.
func (s *Service) bulkTaskView(ctx context.Context, t *storage.BulkTask, names map[string]string) BulkTaskView {
	v := BulkTaskView{
		ID: t.ID, ProjectID: t.ProjectID, Kind: t.Kind, Title: t.Title, State: bulkTaskRunning,
		Hosts: t.Hosts(), Counts: map[string]int{}, Selector: t.Selector, MaxConcurrency: t.MaxConcurrency,
		StopAfter: t.StopAfter, ScriptID: t.ScriptID, Scheduled: t.Scheduled, NewHosts: t.NewHosts, RetryOf: t.RetryOf, HostUser: t.HostUser, CreatedBy: t.CreatedBy, CreatedAtMs: t.CreatedAt,
		CancelledAtMs: t.CancelledAt, CancelledBy: t.CancelledBy, FinishedAtMs: t.FinishedAt,
	}
	for _, state := range storage.BulkStates {
		v.Counts[state] = t.Counts[state]
	}
	if len(t.Codes) > 0 {
		v.Codes = t.Codes
	}
	if t.FinishedAt != 0 {
		v.State = bulkTaskFinished
		if t.Kind == bulkKindFileSend {
			v.FileUntilMs = heldUntil(t).UnixMilli()
		}
	}
	if t.Request != "" {
		v.Request = json.RawMessage(t.Request)
	}
	v.CreatedByName = s.username(ctx, t.CreatedBy, names)
	return v
}

// username is the name of a user, also of a deleted one, or "" when there is no
// such user. names caches them by id.
func (s *Service) username(ctx context.Context, id string, names map[string]string) string {
	if id == "" {
		return ""
	}
	name, ok := names[id]
	if !ok {
		if found, err := s.db.Users().Names(ctx, []string{id}); err == nil {
			name = found[id]
		}
		names[id] = name
	}
	return name
}

// bulkTaskNow is task id as it is now.
func (s *Service) bulkTaskNow(ctx context.Context, reach storage.HostReach, id string) (*BulkTaskView, error) {
	t, err := s.db.BulkTasks().Get(ctx, reach, id)
	if t == nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "read bulk task", Err: err}
	}
	v := s.bulkTaskView(ctx, t, map[string]string{})
	return &v, nil
}

func (s *Service) getBulkTask(ctx context.Context, c *Call, _ *BulkTaskRequest) (*BulkTaskView, error) {
	v := s.bulkTaskView(ctx, c.Object.(*storage.BulkTask), map[string]string{})
	return &v, nil
}

func (s *Service) listBulkTaskHosts(ctx context.Context, c *Call, req *ListBulkTaskHostsRequest) (*BulkTaskHostsPage, error) {
	page, err := req.page()
	if err != nil {
		return nil, err
	}
	t := c.Object.(*storage.BulkTask)
	f := storage.BulkHostFilter{PageOpts: page}
	if req.State != "" {
		f.States = strings.Split(req.State, ",")
		if err := checkBulkStates(f.States, storage.BulkStates); err != nil {
			return nil, err
		}
	}
	if req.Code != "" {
		f.Codes = strings.Split(req.Code, ",")
	}
	hosts, next, err := s.db.BulkTasks().HostsPage(ctx, c.visible(), t.ID, f)
	if err != nil {
		return nil, listError("list bulk task hosts", err)
	}
	out := &BulkTaskHostsPage{Hosts: make([]BulkTaskHostView, len(hosts)), NextCursor: next}
	for i, h := range hosts {
		v := bulkTaskHostView(t.Kind, h)
		if v.Packages != nil {
			v.Packages.Changes, v.Packages.Log = nil, ""
		}
		if v.Removed != nil {
			v.Removed.Failures = nil
		}
		out.Hosts[i] = v
	}
	return out, nil
}

// checkBulkStates refuses a state, narrowed by a code or not, that is not
// one of allowed.
func checkBulkStates(states, allowed []string) error {
	for _, term := range states {
		st, code, narrowed := strings.Cut(term, ":")
		if narrowed && strings.TrimPrefix(code, "!") == "" {
			return Errorf(apierror.CodeInvalidArgument, "state %q names no code", term)
		}
		if !slices.Contains(allowed, st) {
			return Errorf(apierror.CodeInvalidArgument, "state %q is not one of %s", st, strings.Join(allowed, ", "))
		}
	}
	return nil
}

func bulkTaskHostView(kind string, h *storage.BulkTaskHost) BulkTaskHostView {
	v := BulkTaskHostView{
		Seq: h.Seq, HostID: h.HostID, AgentID: h.AgentID, Hostname: h.Hostname,
		State: h.State, Code: h.Code, Error: h.Error, StartedAtMs: h.StartedAt, FinishedAtMs: h.FinishedAt,
	}
	switch kind {
	case bulkKindExec:
		if h.Result != "" {
			r := bulkExecReply(h)
			v.Reply = &r
			if ex := r.Resp.GetExec(); ex != nil {
				v.ExitCode, v.Output = &ex.ExitCode, outputPreview(ex)
			}
		}
	case bulkKindConnect:
		v.Connection = connectionOf(h)
	case bulkKindAgentUpgrade:
		v.Upgrade = upgradeOutcomeOf(h)
	case bulkKindPluginInstall, bulkKindPluginUpgrade:
		v.Plugin = pluginResultOf(h)
	case bulkKindPackageCheck, bulkKindPackageInstall:
		v.Packages = packageUpdatesOf(h)
	case bulkKindSSHKeyAdd, bulkKindSSHKeyRemove, bulkKindSSHKeyRestore:
		v.SSHKeys = sshKeyChangesOf(h)
	case bulkKindFileSend, bulkKindFileRestore:
		v.File = fileChangeOf(h)
	case bulkKindFileDelete, bulkKindFileTrash:
		v.Removed = pathsRemovedOf(h)
	}
	return v
}

// maxOutputPreview is the bytes of a command's output a host list shows.
const maxOutputPreview = 200

// outputPreview is the start of what a command printed: of its stderr
// when it failed and wrote any, else of its stdout.
func outputPreview(ex *v2pb.ExecResponse) string {
	out := ex.Stdout
	if ex.ExitCode != 0 && len(bytes.TrimSpace(ex.Stderr)) > 0 {
		out = ex.Stderr
	}
	out = bytes.TrimSpace(out)
	return strings.ToValidUTF8(string(out[:min(len(out), maxOutputPreview)]), "")
}

func (s *Service) getBulkTaskHost(ctx context.Context, c *Call, req *BulkTaskHostRequest) (*BulkTaskHostView, error) {
	seq, err := strconv.ParseInt(req.Seq, 10, 32)
	if err != nil || seq < 0 {
		return nil, Errorf(apierror.CodeInvalidArgument, "seq must be a non-negative integer")
	}
	t := c.Object.(*storage.BulkTask)
	h, err := s.db.BulkTasks().Host(ctx, c.visible(), t.ID, int(seq))
	if errors.Is(err, storage.ErrNotFound) {
		return nil, Errorf(apierror.CodeNotFound, "the task has no host %d", seq)
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "read bulk task host", Err: err}
	}
	v := bulkTaskHostView(t.Kind, h)
	return &v, nil
}

// cancelBulkTask cancels the hosts not started yet. An agent reads one
// request and never looks at the stream again, so running hosts finish,
// and so do upgrades and installs under way.
// Cancelling twice, or a finished task, changes nothing.
func (s *Service) cancelBulkTask(ctx context.Context, c *Call, _ *BulkTaskRequest) (*BulkTaskView, error) {
	t := c.Object.(*storage.BulkTask)
	c.setTarget("bulk_task", t.ID, t.Kind)
	n, err := s.bulk.closeQueued(ctx, c.visible(), t, storage.BulkCancelled, bulkCodeCancelled, "cancelled before it started", c.Caller.UserID)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "cancel bulk task", Err: err}
	}
	c.setMeta("kind", t.Kind)
	c.setMeta("cancelled", n)
	return s.bulkTaskNow(ctx, c.visible(), t.ID)
}

// retryableBulkStates are the outcomes a retry may repeat. unknown is
// one the caller has to ask for: the operation may have run.
var retryableBulkStates = []string{storage.BulkFailed, storage.BulkOffline, storage.BulkUnknown, storage.BulkCancelled}

// retryBulkTask repeats a finished task on some of its hosts, as a new
// task through the operation that made it, so the caller is authorized
// for every host, charged and recorded again.
func (s *Service) retryBulkTask(ctx context.Context, c *Call, req *RetryBulkTaskRequest) (*BulkTaskView, error) {
	t := c.Object.(*storage.BulkTask)
	c.setTarget("bulk_task", t.ID, t.Kind)
	states := req.States
	if len(states) == 0 {
		states = []string{storage.BulkFailed, storage.BulkOffline}
	}
	if err := checkBulkStates(states, retryableBulkStates); err != nil {
		return nil, err
	}
	plugin := t.Kind == bulkKindPluginInstall || t.Kind == bulkKindPluginUpgrade
	if req.Confirm && (!plugin || req.Digest == "") {
		return nil, Errorf(apierror.CodeInvalidArgument, "confirm_scope_change is for plugin tasks and needs scope_digest")
	}
	if t.FinishedAt == 0 {
		return nil, Errorf(apierror.CodeConflict, "the task is still running")
	}
	c.setMeta("kind", t.Kind)
	c.setMeta("states", states)
	if len(req.Codes) > 0 {
		c.setMeta("codes", req.Codes)
	}
	if req.Confirm {
		c.setMeta("scope_digest", req.Digest)
	}
	agents, err := s.bulkAgents(ctx, c.visible(), t, storage.BulkHostFilter{States: states, Codes: req.Codes}, req.ScopeApproval)
	if err != nil {
		return nil, err
	}
	c.setMeta("agents", len(agents))
	next, err := s.retryOnAgents(ctx, c.Caller, t, agents, req.ScopeApproval)
	if err != nil {
		return nil, err
	}
	c.setMeta("task_id", next.ID)
	return next, nil
}

func (s *Service) retryOnAgents(ctx context.Context, caller *Caller, t *storage.BulkTask, agents []string, approval ScopeApproval) (*BulkTaskView, error) {
	switch t.Kind {
	case bulkKindPluginInstall, bulkKindPluginUpgrade:
		return s.retryPluginTask(ctx, caller, t, agents, approval)
	case bulkKindPackageCheck, bulkKindPackageInstall:
		return s.retryPackageTask(ctx, caller, t, agents)
	case bulkKindSSHKeyAdd, bulkKindSSHKeyRemove, bulkKindSSHKeyRestore:
		return s.retrySSHKeyTask(ctx, caller, t, agents)
	case bulkKindFileSend, bulkKindFileRestore:
		return s.retryFileTask(ctx, caller, t, agents)
	case bulkKindFileDelete, bulkKindFileTrash:
		return s.retryRemoval(ctx, caller, t, agents)
	case bulkKindAgentUpgrade:
		return s.retryUpgradeBatch(ctx, caller, t, agents)
	case bulkKindHostReport:
		return s.retryHostReport(ctx, caller, t, agents)
	case bulkKindConnect:
		return s.retryBulkConnect(ctx, caller, t, agents)
	default:
		return s.retryBulkExec(ctx, caller, t, agents)
	}
}

// bulkAgents lists the agents of f's hosts of t in reach that are still in its
// project; with an approval, only of those that wait for it.
func (s *Service) bulkAgents(ctx context.Context, reach storage.HostReach, t *storage.BulkTask, f storage.BulkHostFilter, a ScopeApproval) ([]string, error) {
	hosts, err := s.db.BulkTasks().Hosts(ctx, reach, t.ID, f)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "read bulk task", Err: err}
	}
	var agents []string
	for _, h := range hosts {
		if a.Confirm && !waitsForApproval(h, a.Digest) {
			continue
		}
		now, err := s.db.Hosts().GetByAgentID(ctx, h.AgentID)
		switch {
		case err != nil && !errors.Is(err, storage.ErrNotFound):
			return nil, &Error{Kind: apierror.CodeInternal, Msg: "agent lookup", Err: err}
		case err == nil && now.ProjectID == t.ProjectID:
			agents = append(agents, h.AgentID)
		}
	}
	if len(agents) == 0 {
		return nil, Errorf(apierror.CodeConflict, "no host of this task in the project is one to retry")
	}
	return agents, nil
}

func (s *Service) retryBulkExec(ctx context.Context, caller *Caller, t *storage.BulkTask, agents []string) (*BulkTaskView, error) {
	var cmd execTask
	if t.Request == "" || json.Unmarshal([]byte(t.Request), &cmd) != nil {
		return nil, Errorf(apierror.CodeConflict, "the stored command cannot be read; send it again")
	}
	if len(cmd.EnvNames) > 0 {
		return nil, Errorf(apierror.CodeConflict, "the command had environment values, which are not kept; send it again")
	}
	res, err := s.BulkExec.Do(ctx, caller, &BulkExecRequest{
		Project: t.ProjectID, Agents: agents, MaxConcurrency: t.MaxConcurrency, Selector: t.Selector,
		Command: cmd.Command, Args: cmd.Args, Shell: cmd.Shell, Cwd: cmd.Cwd, TimeoutMs: cmd.TimeoutMs,
		BulkTaskOptions: BulkTaskOptions{Async: true, RetryOf: t.ID}, script: cmd.again(t),
	})
	if err != nil {
		return nil, err
	}
	return res.Task, nil
}

func (s *Service) retryUpgradeBatch(ctx context.Context, caller *Caller, t *storage.BulkTask, agents []string) (*BulkTaskView, error) {
	var target UpgradeTarget
	if t.Request == "" || json.Unmarshal([]byte(t.Request), &target) != nil {
		return nil, Errorf(apierror.CodeConflict, "the stored request cannot be read; send it again")
	}
	b, err := s.StartUpgradeBatch.Do(ctx, caller, &StartUpgradeBatchRequest{
		Project: t.ProjectID, AgentIDs: agents, TargetVersion: target.TargetVersion, Channel: target.Channel,
		MaxConcurrency: t.MaxConcurrency, Selector: t.Selector, RetryOf: t.ID,
	})
	if err != nil {
		return nil, err
	}
	// Its hosts are those that caller named.
	return s.bulkTaskNow(ctx, storage.AllHosts(), b.ID)
}

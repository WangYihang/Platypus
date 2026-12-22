package operations

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Reading, cancelling and retrying stored bulk tasks (#533). The
// permission is that of what a task does (Scope.BulkTask), not of who
// started it. None of these is a tool for AI agents: their output comes
// from many hosts at once.

// ListBulkTasksRequest lists a project's bulk tasks, newest first.
type ListBulkTasksRequest struct {
	Project string
	// Kind lists one kind only.
	Kind string
	// Active, a boolean as the query string gives it, lists unfinished
	// tasks only.
	Active string
	ListPage
}

func (r *ListBulkTasksRequest) scope() Scope { return Scope{Project: r.Project} }

// BulkTaskView is a bulk task as the API shows it. Times are Unix
// milliseconds, 0 when unset.
type BulkTaskView struct {
	ID        string `json:"id"`
	ProjectID string `json:"project_id"`
	Kind      string `json:"kind"`
	// Title says in one line what the task does.
	Title string `json:"title"`
	// State is running until every host has an outcome, then finished.
	State string `json:"state" enums:"running,finished"`
	// Hosts is the number of hosts, Counts how many are in each state.
	Hosts          int            `json:"hosts"`
	Counts         map[string]int `json:"counts"`
	Selector       string         `json:"selector,omitempty"`
	MaxConcurrency int            `json:"max_concurrency"`
	// RetryOf is the task this one repeats for some of its hosts.
	RetryOf       string `json:"retry_of,omitempty"`
	CreatedBy     string `json:"created_by"`
	CreatedByName string `json:"created_by_name,omitempty"`
	CreatedAtMs   int64  `json:"created_at_ms"`
	CancelledAtMs int64  `json:"cancelled_at_ms,omitempty"`
	CancelledBy   string `json:"cancelled_by,omitempty"`
	FinishedAtMs  int64  `json:"finished_at_ms,omitempty"`
	// Request is what was asked for, on a single task only. For a
	// command: command, args, cwd, timeout_ms and env_names (the names
	// of its environment variables; their values are not kept).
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
	// State limits the list to these states, separated by commas.
	State string
	ListPage
}

// BulkTaskHostRequest names one host of a bulk task by its position.
type BulkTaskHostRequest struct {
	BulkTaskRequest
	Seq string
}

// BulkTaskHostView is one host of a bulk task.
type BulkTaskHostView struct {
	Seq      int    `json:"seq"`
	HostID   string `json:"host_id"`
	AgentID  string `json:"agent_id"`
	Hostname string `json:"hostname"`
	State    string `json:"state" enums:"queued,running,succeeded,failed,offline,cancelled,unknown"`
	// Code refines state for programs, such as exit_nonzero, not_sent,
	// no_reply, server_stopped, forbidden or host_archived.
	Code         string `json:"code,omitempty"`
	Error        string `json:"error,omitempty"`
	StartedAtMs  int64  `json:"started_at_ms,omitempty"`
	FinishedAtMs int64  `json:"finished_at_ms,omitempty"`
	// Reply is the answer of a host that ran a command, on a single
	// host only.
	Reply *BulkReply `json:"-"`
}

// BulkTaskHostsPage is one page of a bulk task's hosts.
type BulkTaskHostsPage struct {
	Hosts      []BulkTaskHostView
	NextCursor string
}

// RetryBulkTaskRequest repeats a finished task on the hosts whose state
// is one of States: failed and offline when empty.
type RetryBulkTaskRequest struct {
	BulkTaskRequest
	States []string
}

func (s *Service) registerBulkTasks() {
	audit := func(action string) *AuditSpec {
		return &AuditSpec{Category: storage.CategoryCommand, Action: action, Target: TargetProject}
	}
	s.ListBulkTasks = define(s, Spec{Name: "bulk_task_list", Action: authz.HostsRead}, s.listBulkTasks)
	// The interceptor asks for the permission of the task's kind.
	s.GetBulkTask = define(s, Spec{Name: "bulk_task_get", Action: authz.HostsRead}, s.getBulkTask)
	s.ListBulkTaskHosts = define(s, Spec{Name: "bulk_task_hosts", Action: authz.HostsRead}, s.listBulkTaskHosts)
	s.GetBulkTaskHost = define(s, Spec{Name: "bulk_task_host", Action: authz.HostsRead}, s.getBulkTaskHost)
	s.CancelBulkTask = define(s, Spec{
		Name: "bulk_task_cancel", Action: authz.HostsRead, SideEffect: Additive, Audit: audit("bulk_task.cancel"),
	}, s.cancelBulkTask)
	// The new task draws on the rate limit through its own operation.
	s.RetryBulkTask = define(s, Spec{
		Name: "bulk_task_retry", Action: authz.HostsRead, SideEffect: Destructive, Audit: audit("bulk_task.retry"),
	}, s.retryBulkTask)
}

func (s *Service) listBulkTasks(ctx context.Context, c *Call, req *ListBulkTasksRequest) (*BulkTasksPage, error) {
	page, err := req.page()
	if err != nil {
		return nil, err
	}
	f := storage.BulkTaskFilter{ProjectID: c.Resource.ProjectID, PageOpts: page}
	if req.Active != "" {
		if f.Active, err = strconv.ParseBool(req.Active); err != nil {
			return nil, Errorf(KindInvalidArgument, "active must be true or false")
		}
	}
	if _, ok := s.bulk.kinds[req.Kind]; req.Kind != "" && !ok {
		return nil, Errorf(KindInvalidArgument, "unknown kind %q", req.Kind)
	}
	if f.Kinds, err = s.visibleBulkKinds(ctx, c, req.Kind); err != nil {
		return nil, err
	}
	tasks, next, err := s.db.BulkTasks().List(ctx, f)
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

// visibleBulkKinds lists the kinds (or only, when set) whose tasks the
// caller may see in the call's project.
func (s *Service) visibleBulkKinds(ctx context.Context, c *Call, only string) ([]string, error) {
	var kinds []string
	for name, kind := range s.bulk.kinds {
		if only != "" && name != only {
			continue
		}
		err := s.mayInProject(ctx, c.Caller, kind.action, c.Resource.ProjectID)
		var denied *authz.Denied
		switch {
		case err == nil:
			kinds = append(kinds, name)
		case !errors.As(err, &denied):
			return nil, fromAuthz(err)
		}
	}
	return kinds, nil
}

// bulkTaskView projects t. names caches usernames by id.
func (s *Service) bulkTaskView(ctx context.Context, t *storage.BulkTask, names map[string]string) BulkTaskView {
	v := BulkTaskView{
		ID: t.ID, ProjectID: t.ProjectID, Kind: t.Kind, Title: t.Title, State: bulkTaskRunning,
		Hosts: t.Hosts(), Counts: map[string]int{}, Selector: t.Selector, MaxConcurrency: t.MaxConcurrency,
		RetryOf: t.RetryOf, CreatedBy: t.CreatedBy, CreatedAtMs: t.CreatedAt,
		CancelledAtMs: t.CancelledAt, CancelledBy: t.CancelledBy, FinishedAtMs: t.FinishedAt,
	}
	for _, state := range storage.BulkStates {
		v.Counts[state] = t.Counts[state]
	}
	if t.FinishedAt != 0 {
		v.State = bulkTaskFinished
	}
	if t.Request != "" {
		v.Request = json.RawMessage(t.Request)
	}
	name, ok := names[t.CreatedBy]
	if !ok {
		// A deleted user has no name; the id says enough.
		if u, err := s.db.Users().GetByID(ctx, t.CreatedBy); err == nil {
			name = u.Username
		}
		names[t.CreatedBy] = name
	}
	v.CreatedByName = name
	return v
}

// bulkTaskNow is task id as it is now.
func (s *Service) bulkTaskNow(ctx context.Context, id string) (*BulkTaskView, error) {
	t, err := s.db.BulkTasks().Get(ctx, id)
	if t == nil {
		return nil, &Error{Kind: KindInternal, Msg: "read bulk task", Err: err}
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
	var states []string
	if req.State != "" {
		states = strings.Split(req.State, ",")
		if err := checkBulkStates(states, storage.BulkStates); err != nil {
			return nil, err
		}
	}
	hosts, next, err := s.db.BulkTasks().HostsPage(ctx, c.Object.(*storage.BulkTask).ID, states, page)
	if err != nil {
		return nil, listError("list bulk task hosts", err)
	}
	out := &BulkTaskHostsPage{Hosts: make([]BulkTaskHostView, len(hosts)), NextCursor: next}
	for i, h := range hosts {
		out.Hosts[i] = bulkTaskHostView(h)
	}
	return out, nil
}

func checkBulkStates(states, allowed []string) error {
	for _, st := range states {
		if !slices.Contains(allowed, st) {
			return Errorf(KindInvalidArgument, "state %q is not one of %s", st, strings.Join(allowed, ", "))
		}
	}
	return nil
}

func bulkTaskHostView(h *storage.BulkTaskHost) BulkTaskHostView {
	return BulkTaskHostView{
		Seq: h.Seq, HostID: h.HostID, AgentID: h.AgentID, Hostname: h.Hostname,
		State: h.State, Code: h.Code, Error: h.Error, StartedAtMs: h.StartedAt, FinishedAtMs: h.FinishedAt,
	}
}

func (s *Service) getBulkTaskHost(ctx context.Context, c *Call, req *BulkTaskHostRequest) (*BulkTaskHostView, error) {
	seq, err := strconv.ParseInt(req.Seq, 10, 32)
	if err != nil || seq < 0 {
		return nil, Errorf(KindInvalidArgument, "seq must be a non-negative integer")
	}
	h, err := s.db.BulkTasks().Host(ctx, c.Object.(*storage.BulkTask).ID, int(seq))
	if errors.Is(err, storage.ErrNotFound) {
		return nil, Errorf(KindNotFound, "the task has no host %d", seq)
	}
	if err != nil {
		return nil, &Error{Kind: KindInternal, Msg: "read bulk task host", Err: err}
	}
	v := bulkTaskHostView(h)
	if h.Result != "" {
		r := bulkExecReply(h)
		v.Reply = &r
	}
	return &v, nil
}

// cancelBulkTask cancels the hosts not started yet. An agent reads one
// request and never looks at the stream again, so running hosts finish.
// Cancelling twice, or a finished task, changes nothing.
func (s *Service) cancelBulkTask(ctx context.Context, c *Call, _ *BulkTaskRequest) (*BulkTaskView, error) {
	t := c.Object.(*storage.BulkTask)
	c.setTarget("bulk_task", t.ID, t.Kind)
	n, err := s.bulk.closeQueued(ctx, t, storage.BulkCancelled, bulkCodeCancelled, "cancelled before it started", c.Caller.UserID)
	if err != nil {
		return nil, &Error{Kind: KindInternal, Msg: "cancel bulk task", Err: err}
	}
	c.setMeta("kind", t.Kind)
	c.setMeta("cancelled", n)
	return s.bulkTaskNow(ctx, t.ID)
}

// retryableBulkStates are the outcomes a retry may repeat. unknown is
// one the caller has to ask for: the command may have run.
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
	if t.FinishedAt == 0 {
		return nil, Errorf(KindConflict, "the task is still running")
	}
	agents, err := s.bulkAgentsIn(ctx, t, states)
	if err != nil {
		return nil, err
	}
	c.setMeta("kind", t.Kind)
	c.setMeta("states", states)
	c.setMeta("agents", len(agents))
	if t.Kind != bulkKindExec {
		return nil, Errorf(KindUnsupported, "tasks of kind %s cannot be retried", t.Kind)
	}
	next, err := s.retryBulkExec(ctx, c.Caller, t, agents)
	if err != nil {
		return nil, err
	}
	c.setMeta("task_id", next.ID)
	return next, nil
}

// bulkAgentsIn lists the agents of t's hosts in one of states that are
// still in its project.
func (s *Service) bulkAgentsIn(ctx context.Context, t *storage.BulkTask, states []string) ([]string, error) {
	hosts, err := s.db.BulkTasks().Hosts(ctx, t.ID)
	if err != nil {
		return nil, &Error{Kind: KindInternal, Msg: "read bulk task", Err: err}
	}
	var agents []string
	for _, h := range hosts {
		if !slices.Contains(states, h.State) {
			continue
		}
		now, err := s.db.Hosts().GetByAgentID(ctx, h.AgentID)
		switch {
		case err != nil && !errors.Is(err, storage.ErrNotFound):
			return nil, &Error{Kind: KindInternal, Msg: "agent lookup", Err: err}
		case err == nil && now.ProjectID == t.ProjectID:
			agents = append(agents, h.AgentID)
		}
	}
	if len(agents) == 0 {
		return nil, Errorf(KindConflict, "no host of this task in the project is %s", strings.Join(states, " or "))
	}
	return agents, nil
}

func (s *Service) retryBulkExec(ctx context.Context, caller *Caller, t *storage.BulkTask, agents []string) (*BulkTaskView, error) {
	var cmd execTask
	if t.Request == "" || json.Unmarshal([]byte(t.Request), &cmd) != nil {
		return nil, Errorf(KindConflict, "the stored command cannot be read; send it again")
	}
	if len(cmd.EnvNames) > 0 {
		return nil, Errorf(KindConflict, "the command had environment values, which are not kept; send it again")
	}
	res, err := s.BulkExec.Do(ctx, caller, &BulkExecRequest{
		BulkRequest: BulkRequest{Project: t.ProjectID, Agents: agents, MaxConcurrency: t.MaxConcurrency, Selector: t.Selector},
		Command:     cmd.Command, Args: cmd.Args, Cwd: cmd.Cwd, TimeoutMs: cmd.TimeoutMs,
		Async: true, RetryOf: t.ID,
	})
	if err != nil {
		return nil, err
	}
	return res.Task, nil
}
